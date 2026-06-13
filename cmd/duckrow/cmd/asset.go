package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/barysiuk/duckrow/internal/core"
	"github.com/barysiuk/duckrow/internal/core/asset"
	"github.com/barysiuk/duckrow/internal/core/system"
	"github.com/spf13/cobra"
)

// registerAssetCommands dynamically creates CLI subcommands for each
// registered asset kind. Called from root.go init().
func registerAssetCommands() {
	for _, kind := range asset.Kinds() {
		handler, _ := asset.Get(kind)
		cmd := buildAssetCommand(kind, handler)
		rootCmd.AddCommand(cmd)
	}
}

// buildAssetCommand creates a Cobra command tree for one asset kind:
//
//	duckrow <kind> install <source-or-name>
//	duckrow <kind> uninstall <name>
//	duckrow <kind> list
//	duckrow <kind> sync
//	duckrow <kind> outdated  (file-based kinds only)
//	duckrow <kind> update    (file-based kinds only)
func buildAssetCommand(kind asset.Kind, handler asset.Handler) *cobra.Command {
	name := string(kind)
	display := handler.DisplayName()
	lower := strings.ToLower(display)

	parent := &cobra.Command{
		Use:   name,
		Short: fmt.Sprintf("Manage %ss", lower),
		Long:  fmt.Sprintf("Install, uninstall, and manage %ss.", lower),
	}

	// --- install ---
	installCmd := &cobra.Command{
		Use:   "install <source-or-name>",
		Short: fmt.Sprintf("Install %s(s) from a source or registry", lower),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAssetInstall(cmd, args, kind)
		},
	}
	installCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
	installCmd.Flags().Bool("global", false, "Target user/global system locations")
	installCmd.Flags().StringP("registry", "r", "", "Limit to a specific registry")
	addSystemsFlag(installCmd)
	installCmd.Flags().Bool("no-lock", false, "Skip lock file update")
	installCmd.Flags().Bool("force", false, "Overwrite existing")
	addJSONFlag(installCmd)
	// Skill-specific flag
	if kind == asset.KindSkill {
		installCmd.Flags().Bool("internal", false, "Include internal skills")
	}
	parent.AddCommand(installCmd)

	// --- uninstall ---
	uninstallCmd := &cobra.Command{
		Use:   "uninstall [name]",
		Short: fmt.Sprintf("Remove an installed %s", lower),
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAssetUninstall(cmd, args, kind)
		},
	}
	uninstallCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
	uninstallCmd.Flags().Bool("global", false, "Target user/global system locations")
	uninstallCmd.Flags().Bool("no-lock", false, "Remove without updating the lock file")
	uninstallCmd.Flags().Bool("all", false, fmt.Sprintf("Remove all installed %ss", lower))
	addJSONFlag(uninstallCmd)
	parent.AddCommand(uninstallCmd)

	// --- list ---
	listCmd := &cobra.Command{
		Use:   "list",
		Short: fmt.Sprintf("List installed %ss", lower),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAssetList(cmd, kind)
		},
	}
	listCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
	listCmd.Flags().Bool("global", false, "List user/global installations")
	addJSONFlag(listCmd)
	parent.AddCommand(listCmd)

	// --- sync ---
	syncCmd := &cobra.Command{
		Use:   "sync",
		Short: fmt.Sprintf("Install %ss from lock file", lower),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAssetSync(cmd, kind)
		},
	}
	syncCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
	syncCmd.Flags().Bool("global", false, "Sync user/global installations")
	syncCmd.Flags().Bool("dry-run", false, "Show what would be done without making changes")
	syncCmd.Flags().Bool("force", false, "Overwrite existing entries")
	addJSONFlag(syncCmd)
	addSystemsFlag(syncCmd)
	parent.AddCommand(syncCmd)

	// --- outdated and update (source-based kinds only) ---
	if kind != asset.KindMCP {
		outdatedCmd := &cobra.Command{
			Use:   "outdated",
			Short: fmt.Sprintf("Show %ss with available updates", lower),
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				return runAssetOutdated(cmd, kind)
			},
		}
		outdatedCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
		addJSONFlag(outdatedCmd)
		parent.AddCommand(outdatedCmd)

		updateCmd := &cobra.Command{
			Use:   "update [name]",
			Short: fmt.Sprintf("Update %s(s) to the available commit", lower),
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runAssetUpdate(cmd, args, kind)
			},
		}
		updateCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
		updateCmd.Flags().Bool("all", false, fmt.Sprintf("Update all %ss in the lock file", lower))
		updateCmd.Flags().Bool("dry-run", false, "Show what would be updated without making changes")
		addJSONFlag(updateCmd)
		addSystemsFlag(updateCmd)
		parent.AddCommand(updateCmd)
	}

	return parent
}

// ---------------------------------------------------------------------------
// runAssetInstall — shared install handler for all asset kinds
// ---------------------------------------------------------------------------

func runAssetInstall(cmd *cobra.Command, args []string, kind asset.Kind) error {
	if err := validateScopeFlags(cmd); err != nil {
		return err
	}
	global := isGlobalScope(cmd)

	d, err := newDeps()
	if err != nil {
		return err
	}

	registryFilter, _ := cmd.Flags().GetString("registry")
	noLock, _ := cmd.Flags().GetBool("no-lock")
	force, _ := cmd.Flags().GetBool("force")
	jsonOutput := wantsJSON(cmd)

	cfg, err := d.config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	arg := args[0]

	// Reject local paths explicitly.
	if strings.HasPrefix(arg, "./") || strings.HasPrefix(arg, "../") ||
		strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, "~/") {
		return fmt.Errorf("local path installs are not supported: %q\nUse a git URL (https://... or git@...) or a registry name", arg)
	}

	isURL := strings.HasPrefix(arg, "https://") || strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "git@")

	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return err
	}

	targetSystems, err := resolveTargetSystems(cmd)
	if err != nil {
		return err
	}

	if global {
		targetSystems, err = resolveGlobalTargetSystems(kind, targetSystems)
		if err != nil {
			return err
		}
	} else if targetSystems != nil && kind == asset.KindSkill {
		// Resolve additional systems: for skills, add universal systems to any
		// explicitly requested non-universal systems. MCP defaults to detected.
		// User specified --systems: add universal systems.
		targetSystems = append(system.Universal(), targetSystems...)
		targetSystems = deduplicateSystems(targetSystems)
	}

	orch := core.NewOrchestrator()

	switch kind {
	case asset.KindSkill:
		return installSkill(cmd, orch, cfg, arg, isURL, registryFilter, targetDir, targetSystems, noLock, force, jsonOutput, global, d)
	case asset.KindMCP:
		return installMCP(orch, cfg, arg, registryFilter, targetDir, targetSystems, noLock, force, jsonOutput, global, d)
	case asset.KindAgent:
		return installAgent(orch, cfg, arg, isURL, registryFilter, targetDir, targetSystems, noLock, force, jsonOutput, global, d)
	default:
		return fmt.Errorf("install not implemented for kind %q", kind)
	}
}

// installSkill handles skill-specific install logic.
func installSkill(
	cmd *cobra.Command,
	orch *core.Orchestrator,
	cfg *core.Config,
	arg string,
	isURL bool,
	registryFilter string,
	targetDir string,
	targetSystems []system.System,
	noLock, force bool,
	jsonOutput bool,
	global bool,
	d *deps,
) error {
	internal, _ := cmd.Flags().GetBool("internal")

	var source *core.ParsedSource
	var registryCommit string
	var skillFilter string
	var err error

	if isURL {
		if registryFilter != "" {
			return fmt.Errorf("--registry cannot be used with a direct URL source")
		}
		source, err = core.ParseSource(arg)
		if err != nil {
			return fmt.Errorf("invalid source: %w", err)
		}
	} else {
		rm := core.NewRegistryManager(d.config.RegistriesDir())
		skillInfo, findErr := rm.FindSkill(cfg.Registries, arg, registryFilter)
		if findErr != nil {
			return findErr
		}
		source, err = core.ParseSource(skillInfo.Skill.Source)
		if err != nil {
			return fmt.Errorf("invalid skill source in registry: %w", err)
		}
		skillFilter = skillInfo.Skill.Name
		registryCommit = skillInfo.Skill.Commit
	}

	source.ApplyCloneURLOverride(cfg.Settings.CloneURLOverrides)

	results, err := orch.InstallFromSource(source, asset.KindSkill, core.OrchestratorInstallOptions{
		TargetDir:       targetDir,
		TargetSystems:   targetSystems,
		IncludeInternal: internal,
		NameFilter:      skillFilter,
		Commit:          registryCommit,
		Force:           force,
		Global:          global,
	})
	if err != nil {
		return err
	}

	// Read existing lock for source-change warnings.
	var existingLock *core.LockFile
	if !noLock {
		if global {
			existingLock, _ = core.ReadGlobalLockFile(d.config.ConfigDir())
		} else {
			existingLock, _ = core.ReadLockFile(targetDir)
		}
	}

	jsonAssets := make([]jsonAsset, 0, len(results))
	lockUpdated := false
	for _, r := range results {
		if !jsonOutput {
			fmt.Fprintf(os.Stdout, "Installed: %s\n", r.Asset.Name)
			if r.Asset.PreparedPath != "" {
				fmt.Fprintf(os.Stdout, "  Path: %s\n", r.Asset.PreparedPath)
			}
			if len(r.Systems) > 0 {
				fmt.Fprintf(os.Stdout, "  Systems: %s\n", joinStrings(r.Systems))
			}
		}

		if !noLock && r.Commit != "" {
			src := r.Asset.Source
			if src == "" {
				src = core.NormalizeSource(source.Host, source.Owner, source.Repo, "")
			}

			// Warn if source changed.
			if existingLock != nil {
				for _, existing := range core.AssetsByKind(existingLock, asset.KindSkill) {
					if existing.Name == r.Asset.Name && existing.Source != src {
						fmt.Fprintf(os.Stderr, "Warning: skill %q source changed from %q to %q\n",
							r.Asset.Name, existing.Source, src)
					}
				}
			}

			entry := asset.LockedAsset{
				Kind:   asset.KindSkill,
				Name:   r.Asset.Name,
				Source: src,
				Commit: r.Commit,
				Ref:    r.Ref,
			}
			if global {
				entry.Data = map[string]any{"systems": r.Systems}
			}
			var lockErr error
			if global {
				lockErr = core.AddOrUpdateGlobalAsset(d.config.ConfigDir(), entry)
			} else {
				lockErr = core.AddOrUpdateAsset(targetDir, entry)
			}
			if lockErr != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
			} else {
				lockUpdated = true
			}
		} else if !noLock && r.Commit == "" {
			fmt.Fprintf(os.Stderr, "Warning: could not determine commit for %q; not pinned in lock file\n", r.Asset.Name)
		}
		jsonAssets = append(jsonAssets, orchestratorResultJSON(r))
	}
	if jsonOutput {
		return writeJSON(jsonResult{
			OK:          true,
			Action:      "install",
			Kind:        asset.KindSkill,
			TargetDir:   targetDir,
			Global:      global,
			LockUpdated: lockUpdated,
			Counts:      &jsonCounts{Installed: len(results)},
			Assets:      jsonAssets,
		})
	}
	return nil
}

// installMCP handles MCP-specific install logic.
func installMCP(
	orch *core.Orchestrator,
	cfg *core.Config,
	name string,
	registryFilter string,
	targetDir string,
	targetSystems []system.System,
	noLock, force bool,
	jsonOutput bool,
	global bool,
	d *deps,
) error {
	rm := core.NewRegistryManager(d.config.RegistriesDir())
	mcpInfo, findErr := rm.FindMCP(cfg.Registries, name, registryFilter)
	if findErr != nil {
		return findErr
	}

	// Resolve target systems for MCP.
	if global {
		// Already resolved before dispatch.
	} else if targetSystems == nil {
		// Default: all MCP-capable systems detected in the folder.
		detected := system.DetectInFolder(targetDir)
		targetSystems = filterMCPCapable(detected)
		if len(targetSystems) == 0 {
			// Fall back to all MCP-capable systems.
			targetSystems = filterMCPCapable(system.All())
		}
	} else {
		targetSystems = filterMCPCapable(targetSystems)
		if len(targetSystems) == 0 {
			return fmt.Errorf("none of the specified systems support MCP configurations")
		}
	}

	if !jsonOutput {
		fmt.Fprintf(os.Stdout, "Installing MCP %q from registry %q...\n\n", name, mcpInfo.RegistryName)
	}

	// Build asset from MCP entry.
	meta, ok := mcpInfo.MCP.Meta.(asset.MCPMeta)
	if !ok {
		return fmt.Errorf("invalid MCP metadata")
	}
	a := asset.Asset{
		Kind:        asset.KindMCP,
		Name:        mcpInfo.MCP.Name,
		Description: mcpInfo.MCP.Description,
		Meta:        meta,
	}

	// Install into each target system.
	if !jsonOutput {
		fmt.Fprintln(os.Stdout, "Wrote MCP config to:")
	}
	var systemResults []jsonSystemResult
	for _, sys := range targetSystems {
		configPath := resolveMCPConfigPathFromSystem(sys, targetDir, global)

		err := sys.Install(a, targetDir, system.InstallOptions{Force: force, Global: global})
		if err != nil {
			if strings.Contains(err.Error(), "already exists") {
				if !jsonOutput {
					fmt.Fprintf(os.Stdout, "  ! %-24s %q already exists\n", configPath, name)
				}
				systemResults = append(systemResults, jsonSystemResult{Name: sys.Name(), DisplayName: sys.DisplayName(), Path: configPath, Status: "skipped"})
				continue
			}
			fmt.Fprintf(os.Stderr, "  x %-24s error: %s\n", configPath, err.Error())
			systemResults = append(systemResults, jsonSystemResult{Name: sys.Name(), DisplayName: sys.DisplayName(), Path: configPath, Status: "error"})
			continue
		}

		if !jsonOutput {
			fmt.Fprintf(os.Stdout, "  + %-24s (%s)\n", configPath, sys.DisplayName())
		}
		systemResults = append(systemResults, jsonSystemResult{Name: sys.Name(), DisplayName: sys.DisplayName(), Path: configPath, Status: "installed"})
	}

	// Update lock file.
	requiredEnv := core.ExtractRequiredEnv(meta.Env)
	lockUpdated := false
	if !noLock {
		entry := lockedMCPEntry(name, mcpInfo.RegistryName, meta, global, targetSystems)
		var lockErr error
		if global {
			lockErr = core.AddOrUpdateGlobalAsset(d.config.ConfigDir(), entry)
		} else {
			lockErr = core.AddOrUpdateAsset(targetDir, entry)
		}
		if lockErr != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
		} else {
			lockUpdated = true
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "\nUpdated %s\n", lockFileDisplayName(global))
			}
		}

		if len(requiredEnv) > 0 && !jsonOutput {
			fmt.Fprintln(os.Stdout, "\n! The following environment variables are required:")
			for _, v := range requiredEnv {
				fmt.Fprintf(os.Stdout, "  %s  (used by %s)\n", v, name)
			}
			fmt.Fprintln(os.Stdout, "\n  Add values to .env.duckrow or ~/.duckrow/.env.duckrow")
		}
	}

	if jsonOutput {
		return writeJSON(jsonResult{
			OK:          true,
			Action:      "install",
			Kind:        asset.KindMCP,
			TargetDir:   targetDir,
			Global:      global,
			LockUpdated: lockUpdated,
			Counts:      &jsonCounts{Installed: countSystemStatus(systemResults, "installed"), Skipped: countSystemStatus(systemResults, "skipped"), Errors: countSystemStatus(systemResults, "error")},
			Assets:      []jsonAsset{{Kind: asset.KindMCP, Name: name, Description: a.Description, Registry: mcpInfo.RegistryName, RequiredEnv: requiredEnv}},
			Systems:     systemResults,
		})
	}
	fmt.Fprintf(os.Stdout, "\nMCP %q installed successfully.\n", name)
	return nil
}

// ---------------------------------------------------------------------------
// runAssetUninstall — shared uninstall handler for all asset kinds
// ---------------------------------------------------------------------------

func runAssetUninstall(cmd *cobra.Command, args []string, kind asset.Kind) error {
	if err := validateScopeFlags(cmd); err != nil {
		return err
	}
	global := isGlobalScope(cmd)

	all, _ := cmd.Flags().GetBool("all")
	jsonOutput := wantsJSON(cmd)

	if len(args) == 0 && !all {
		return fmt.Errorf("specify a name or use --all")
	}
	if len(args) > 0 && all {
		return fmt.Errorf("cannot specify a name with --all")
	}

	noLock, _ := cmd.Flags().GetBool("no-lock")
	d, err := newDeps()
	if err != nil {
		return err
	}

	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return err
	}

	orch := core.NewOrchestrator()

	switch kind {
	case asset.KindSkill:
		removed, err := uninstallSkill(orch, targetDir, args, all, noLock, jsonOutput, global, d)
		if err != nil {
			return err
		}
		if jsonOutput {
			return writeJSON(uninstallResultJSONScoped(kind, targetDir, global, !noLock && len(removed) > 0, removed))
		}
		return nil
	case asset.KindMCP:
		removed, err := uninstallMCP(targetDir, args, all, noLock, jsonOutput, global, d)
		if err != nil {
			return err
		}
		if jsonOutput {
			return writeJSON(uninstallResultJSONScoped(kind, targetDir, global, !noLock && len(removed) > 0, removed))
		}
		return nil
	case asset.KindAgent:
		removed, err := uninstallAgent(orch, targetDir, args, all, noLock, jsonOutput, global, d)
		if err != nil {
			return err
		}
		if jsonOutput {
			return writeJSON(uninstallResultJSONScoped(kind, targetDir, global, !noLock && len(removed) > 0, removed))
		}
		return nil
	default:
		return fmt.Errorf("uninstall not implemented for kind %q", kind)
	}
}

func uninstallSkill(orch *core.Orchestrator, targetDir string, args []string, all, noLock, jsonOutput bool, global bool, d *deps) ([]string, error) {
	if global {
		return uninstallGlobalFileAsset(asset.KindSkill, targetDir, args, all, noLock, jsonOutput, d)
	}
	if all {
		// Scan to find all installed skills, then remove each.
		allInstalled, err := orch.ScanFolder(targetDir)
		if err != nil {
			return nil, fmt.Errorf("scanning folder: %w", err)
		}
		skills := allInstalled[asset.KindSkill]
		if len(skills) == 0 {
			if !jsonOutput {
				fmt.Fprintln(os.Stdout, "No skills installed.")
			}
			return nil, nil
		}

		removed := make([]string, 0, len(skills))
		for _, s := range skills {
			if err := orch.RemoveAsset(asset.KindSkill, s.Name, targetDir, nil); err != nil {
				return nil, fmt.Errorf("removing %q: %w", s.Name, err)
			}
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "Removed: %s\n", s.Name)
			}
			removed = append(removed, s.Name)
		}
		if !jsonOutput {
			fmt.Fprintf(os.Stdout, "\nRemoved %d skill(s).\n", len(skills))
		}

		if !noLock {
			for _, s := range skills {
				if lockErr := core.RemoveAssetEntry(targetDir, asset.KindSkill, s.Name); lockErr != nil {
					fmt.Fprintf(os.Stderr, "Warning: failed to update lock file for %q: %v\n", s.Name, lockErr)
				}
			}
		}
		return removed, nil
	}

	// Single skill uninstall.
	name := args[0]
	if err := orch.RemoveAsset(asset.KindSkill, name, targetDir, nil); err != nil {
		return nil, err
	}
	if !jsonOutput {
		fmt.Fprintf(os.Stdout, "Removed: %s\n", name)
	}

	if !noLock {
		if lockErr := core.RemoveAssetEntry(targetDir, asset.KindSkill, name); lockErr != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
		}
	}
	return []string{name}, nil
}

func uninstallGlobalFileAsset(kind asset.Kind, targetDir string, args []string, all, noLock, jsonOutput bool, d *deps) ([]string, error) {
	lf, err := readScopedLock(targetDir, true, d)
	if err != nil {
		return nil, fmt.Errorf("reading global lock file: %w", err)
	}
	if lf == nil {
		return nil, fmt.Errorf("no %s found", lockFileDisplayName(true))
	}

	locked := core.AssetsByKind(lf, kind)
	if !all {
		name := args[0]
		entry := core.FindLockedAsset(lf, kind, name)
		if entry == nil {
			return nil, fmt.Errorf("%s %q not found in global lock file", kind, name)
		}
		locked = []asset.LockedAsset{*entry}
	}
	if len(locked) == 0 {
		if !jsonOutput {
			handler, _ := asset.Get(kind)
			fmt.Fprintf(os.Stdout, "No %ss installed.\n", strings.ToLower(handler.DisplayName()))
		}
		return nil, nil
	}

	removed := make([]string, 0, len(locked))
	for _, entry := range locked {
		systems, err := resolveGlobalSyncSystems(kind, nil, lockedSystems(entry))
		if err != nil {
			return nil, err
		}
		for _, sys := range systems {
			if err := sys.Remove(kind, entry.Name, ""); err != nil {
				return nil, fmt.Errorf("removing %q from %s: %w", entry.Name, sys.DisplayName(), err)
			}
		}
		if !noLock {
			if err := core.RemoveGlobalAssetEntry(d.config.ConfigDir(), kind, entry.Name); err != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to update global lock file: %v\n", err)
			}
		}
		if !jsonOutput {
			fmt.Fprintf(os.Stdout, "Removed: %s\n", entry.Name)
		}
		removed = append(removed, entry.Name)
	}
	return removed, nil
}

func uninstallMCP(targetDir string, args []string, all, noLock, jsonOutput bool, global bool, d *deps) ([]string, error) {
	lf, err := readScopedLock(targetDir, global, d)
	if err != nil {
		return nil, fmt.Errorf("reading lock file: %w", err)
	}
	if lf == nil {
		return nil, fmt.Errorf("no %s found", lockFileDisplayName(global))
	}

	if all {
		lockedMCPs := core.AssetsByKind(lf, asset.KindMCP)
		if len(lockedMCPs) == 0 {
			if !jsonOutput {
				fmt.Fprintln(os.Stdout, "No MCPs installed.")
			}
			return nil, nil
		}

		removed := make([]string, 0, len(lockedMCPs))
		for _, m := range lockedMCPs {
			if err := removeMCPFromSystems(m.Name, lockedSystems(m), targetDir, jsonOutput, global); err != nil {
				return nil, err
			}
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "Removed: %s\n", m.Name)
			}
			removed = append(removed, m.Name)
		}
		if !jsonOutput {
			fmt.Fprintf(os.Stdout, "\nRemoved %d MCP(s).\n", len(lockedMCPs))
		}

		// Remove all MCP entries from lock file.
		if !noLock {
			for _, m := range lockedMCPs {
				if lockErr := removeScopedAssetEntry(targetDir, global, d, asset.KindMCP, m.Name); lockErr != nil {
					fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
				}
			}
		}
		return removed, nil
	}

	// Single MCP uninstall.
	name := args[0]

	lockedMCP := core.FindLockedAsset(lf, asset.KindMCP, name)
	if lockedMCP == nil {
		return nil, fmt.Errorf("MCP %q not found in lock file", name)
	}

	if !jsonOutput {
		fmt.Fprintf(os.Stdout, "Removing MCP %q...\n\n", name)
	}

	if err := removeMCPFromSystems(name, lockedSystems(*lockedMCP), targetDir, jsonOutput, global); err != nil {
		return nil, err
	}

	if !noLock {
		if lockErr := removeScopedAssetEntry(targetDir, global, d, asset.KindMCP, name); lockErr != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
		} else {
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "\nUpdated %s\n", lockFileDisplayName(global))
			}
		}
	}

	if !jsonOutput {
		fmt.Fprintf(os.Stdout, "\nMCP %q removed.\n", name)
	}
	return []string{name}, nil
}

// removeMCPFromSystems removes an MCP entry from system config files.
func removeMCPFromSystems(name string, systemNames []string, targetDir string, quiet bool, global bool) error {
	var targetSystems []system.System
	if len(systemNames) > 0 {
		var err error
		targetSystems, err = system.ByNames(systemNames)
		if err != nil {
			// Some systems may have been removed; fall back to all MCP-capable.
			targetSystems = filterMCPCapable(system.All())
		}
	} else {
		// No specific systems requested; remove from all MCP-capable systems.
		targetSystems = filterMCPCapable(system.All())
	}

	if !quiet {
		fmt.Fprintln(os.Stdout, "Removed from:")
	}
	for _, sys := range targetSystems {
		if !sys.Supports(asset.KindMCP) {
			continue
		}
		configPath := resolveMCPConfigPathFromSystem(sys, targetDir, global)
		err := sys.Remove(asset.KindMCP, name, targetDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  x %-24s error: %s\n", configPath, err.Error())
			continue
		}
		if !quiet {
			fmt.Fprintf(os.Stdout, "  - %-24s (%s)\n", configPath, sys.DisplayName())
		}
	}
	return nil
}

func lockedRequiredEnv(locked asset.LockedAsset) []string {
	if locked.Data == nil {
		return nil
	}
	if envs, ok := locked.Data["requiredEnv"]; ok {
		switch v := envs.(type) {
		case []string:
			return v
		case []interface{}:
			result := make([]string, 0, len(v))
			for _, item := range v {
				if s, ok := item.(string); ok {
					result = append(result, s)
				}
			}
			return result
		}
	}
	return nil
}

func lockedConfigHash(locked asset.LockedAsset) string {
	if locked.Data == nil {
		return ""
	}
	if v, ok := locked.Data["configHash"].(string); ok {
		return v
	}
	return ""
}

func lockedMCPEntry(name string, registryName string, meta asset.MCPMeta, global bool, systems []system.System) asset.LockedAsset {
	data := map[string]any{
		"registry":   registryName,
		"configHash": core.ComputeConfigHash(meta),
	}
	if requiredEnv := core.ExtractRequiredEnv(meta.Env); len(requiredEnv) > 0 {
		data["requiredEnv"] = requiredEnv
	}
	if global {
		data["systems"] = system.Names(systems)
	}
	return asset.LockedAsset{
		Kind: asset.KindMCP,
		Name: name,
		Data: data,
	}
}

// ---------------------------------------------------------------------------
// runAssetList — shared list handler for all asset kinds
// ---------------------------------------------------------------------------

func runAssetList(cmd *cobra.Command, kind asset.Kind) error {
	if err := validateScopeFlags(cmd); err != nil {
		return err
	}
	global := isGlobalScope(cmd)
	d, err := newDeps()
	if err != nil {
		return err
	}

	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return err
	}
	jsonOutput := wantsJSON(cmd)

	orch := core.NewOrchestrator()
	allInstalled, err := orch.ScanFolder(targetDir)
	if err != nil {
		return fmt.Errorf("scanning folder: %w", err)
	}

	items := allInstalled[kind]

	if kind == asset.KindMCP {
		// MCPs are config-only; list from lock file.
		lf, _ := readScopedLock(targetDir, global, d)
		lockedMCPs := core.AssetsByKind(lf, asset.KindMCP)
		if len(lockedMCPs) == 0 {
			if jsonOutput {
				return writeJSON([]jsonAsset{})
			} else {
				fmt.Fprintln(os.Stdout, "No MCPs installed.")
			}
			return nil
		}
		if jsonOutput {
			assets := make([]jsonAsset, 0, len(lockedMCPs))
			for _, m := range lockedMCPs {
				assets = append(assets, lockedAssetJSON(m))
			}
			return writeJSON(assets)
		}
		for _, m := range lockedMCPs {
			fmt.Fprintf(os.Stdout, "%s\n", m.Name)
		}
		return nil
	}

	if kind == asset.KindAgent {
		if global {
			return listLockedAssets(targetDir, global, d, asset.KindAgent, jsonOutput)
		}
		// Agents are rendered per-system; scan each system to build system lists.
		return listAgents(targetDir, jsonOutput)
	}

	if global {
		return listLockedAssets(targetDir, global, d, kind, jsonOutput)
	}

	// File-based assets (skills).
	if len(items) == 0 {
		if jsonOutput {
			return writeJSON([]jsonAsset{})
		} else {
			handler, _ := asset.Get(kind)
			fmt.Fprintf(os.Stdout, "No %ss installed.\n", strings.ToLower(handler.DisplayName()))
		}
		return nil
	}

	if jsonOutput {
		assets := make([]jsonAsset, 0, len(items))
		for _, item := range items {
			assets = append(assets, installedAssetJSON(item))
		}
		return writeJSON(assets)
	}

	for _, item := range items {
		fmt.Fprintf(os.Stdout, "%s\n", item.Name)
		if item.Description != "" {
			fmt.Fprintf(os.Stdout, "  %s\n", item.Description)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// runAssetSync — shared per-kind sync handler
// ---------------------------------------------------------------------------

// assetSyncResult holds the summary of an asset sync operation.
type assetSyncResult struct {
	installed   int
	skipped     int
	errors      int
	requiredEnv map[string][]string // envVar -> []mcpName (MCP-specific)
}

func runAssetSync(cmd *cobra.Command, kind asset.Kind) error {
	if err := validateScopeFlags(cmd); err != nil {
		return err
	}
	result, err := runAssetSyncInner(cmd, kind)
	if err != nil {
		return err
	}
	jsonOutput := wantsJSON(cmd)
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	targetDir, _ := resolveTargetDir(cmd)
	global := isGlobalScope(cmd)

	handler, _ := asset.Get(kind)
	display := handler.DisplayName()
	if jsonOutput {
		if err := writeJSON(jsonResult{
			OK:          result.errors == 0,
			Action:      "sync",
			Kind:        kind,
			TargetDir:   targetDir,
			Global:      global,
			DryRun:      dryRun,
			Counts:      &jsonCounts{Installed: result.installed, Skipped: result.skipped, Errors: result.errors},
			RequiredEnv: result.requiredEnv,
		}); err != nil {
			return err
		}
		if result.errors > 0 {
			return fmt.Errorf("%d %s(s) failed to sync", result.errors, strings.ToLower(display))
		}
		return nil
	}

	switch kind {
	case asset.KindMCP:
		fmt.Fprintf(os.Stdout, "\nMCPs: %d installed, %d skipped, %d errors\n",
			result.installed, result.skipped, result.errors)
		printRequiredEnvSummary(result.requiredEnv)
	case asset.KindAgent:
		fmt.Fprintf(os.Stdout, "\nAgents: %d installed, %d skipped, %d errors\n",
			result.installed, result.skipped, result.errors)
	default:
		fmt.Fprintf(os.Stdout, "\nSynced: %d installed, %d skipped, %d errors\n",
			result.installed, result.skipped, result.errors)
	}

	if result.errors > 0 {
		return fmt.Errorf("%d %s(s) failed to sync", result.errors, strings.ToLower(display))
	}
	return nil
}

func runAssetSyncInner(cmd *cobra.Command, kind asset.Kind) (*assetSyncResult, error) {
	if err := validateScopeFlags(cmd); err != nil {
		return nil, err
	}
	global := isGlobalScope(cmd)

	d, err := newDeps()
	if err != nil {
		return nil, err
	}

	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return nil, err
	}

	dryRun, _ := cmd.Flags().GetBool("dry-run")
	force, _ := cmd.Flags().GetBool("force")
	quiet := wantsJSON(cmd)

	targetSystems, err := resolveTargetSystems(cmd)
	if err != nil {
		return nil, err
	}

	lf, err := readScopedLock(targetDir, global, d)
	if err != nil {
		return nil, fmt.Errorf("reading lock file: %w", err)
	}
	if lf == nil {
		return nil, fmt.Errorf("no %s found", lockFileDisplayName(global))
	}

	cfg, err := d.config.Load()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}

	switch kind {
	case asset.KindSkill:
		return syncSkills(lf, cfg, targetDir, targetSystems, dryRun, force, quiet, global)
	case asset.KindMCP:
		return syncMCPs(lf, cfg, targetDir, targetSystems, dryRun, force, quiet, global, d)
	case asset.KindAgent:
		return syncAgents(lf, cfg, targetDir, targetSystems, dryRun, force, quiet, global)
	default:
		return &assetSyncResult{}, nil
	}
}

func syncSkills(
	lf *core.LockFile,
	cfg *core.Config,
	targetDir string,
	targetSystems []system.System,
	dryRun, force, quiet bool,
	global bool,
) (*assetSyncResult, error) {
	res := &assetSyncResult{}

	lockedSkills := core.AssetsByKind(lf, asset.KindSkill)
	if len(lockedSkills) == 0 {
		return res, nil
	}

	orch := core.NewOrchestrator()

	for _, skill := range lockedSkills {
		systemsForAsset := targetSystems
		if global {
			var err error
			systemsForAsset, err = resolveGlobalSyncSystems(asset.KindSkill, targetSystems, lockedSystems(skill))
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %s: %v\n", skill.Name, err)
				res.errors++
				continue
			}
		}
		// Check if skill directory already exists.
		skillDir := filepath.Join(targetDir, ".agents", "skills", skill.Name)
		if !force {
			if global {
				systemsForAsset = missingGlobalSystems(asset.KindSkill, skill.Name, systemsForAsset)
				if len(systemsForAsset) == 0 {
					res.skipped++
					if dryRun && !quiet {
						fmt.Fprintf(os.Stdout, "skip: %s (already installed)\n", skill.Name)
					}
					continue
				}
			} else if _, statErr := os.Stat(skillDir); statErr == nil {
				res.skipped++
				if dryRun && !quiet {
					fmt.Fprintf(os.Stdout, "skip: %s (already installed)\n", skill.Name)
				}
				continue
			}
		}

		if dryRun {
			if !quiet {
				fmt.Fprintf(os.Stdout, "install: %s (commit %s)\n", skill.Name, core.TruncateCommit(skill.Commit))
			}
			res.installed++
			continue
		}

		host, owner, repo, subPath, parseErr := core.ParseLockSource(skill.Source)
		if parseErr != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", skill.Name, parseErr)
			res.errors++
			continue
		}

		cloneURL := fmt.Sprintf("https://%s/%s/%s.git", host, owner, repo)
		psource := &core.ParsedSource{
			Type:     core.SourceTypeGit,
			Host:     host,
			Owner:    owner,
			Repo:     repo,
			CloneURL: cloneURL,
			SubPath:  subPath,
		}
		psource.ApplyCloneURLOverride(cfg.Settings.CloneURLOverrides)

		_, installErr := orch.InstallFromSource(psource, asset.KindSkill, core.OrchestratorInstallOptions{
			TargetDir:     targetDir,
			TargetSystems: systemsForAsset,
			NameFilter:    skill.Name,
			Commit:        skill.Commit,
			Force:         force || global,
			Global:        global,
		})
		if installErr != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", skill.Name, installErr)
			res.errors++
			continue
		}

		if !quiet {
			fmt.Fprintf(os.Stdout, "Installed: %s\n", skill.Name)
		}
		res.installed++
	}

	return res, nil
}

func syncMCPs(
	lf *core.LockFile,
	cfg *core.Config,
	targetDir string,
	targetSystems []system.System,
	dryRun, force, quiet bool,
	global bool,
	d *deps,
) (*assetSyncResult, error) {
	result := &assetSyncResult{
		requiredEnv: make(map[string][]string),
	}

	lockedMCPs := core.AssetsByKind(lf, asset.KindMCP)
	if len(lockedMCPs) == 0 {
		return result, nil
	}

	rm := core.NewRegistryManager(d.config.RegistriesDir())

	for _, lockedMCP := range lockedMCPs {
		mcpInfo, findErr := rm.FindMCP(cfg.Registries, lockedMCP.Name, "")
		if findErr != nil {
			fmt.Fprintf(os.Stderr, "! MCP %q: registry %q not configured\n", lockedMCP.Name, lockedMCP.Data["registry"])
			fmt.Fprintf(os.Stderr, "  Run: duckrow registry add <url>\n")
			result.errors++
			continue
		}

		if dryRun {
			if !quiet {
				fmt.Fprintf(os.Stdout, "install: %s (from %s)\n", lockedMCP.Name, mcpInfo.RegistryName)
			}
			result.installed++
			for _, v := range lockedRequiredEnv(lockedMCP) {
				result.requiredEnv[v] = append(result.requiredEnv[v], lockedMCP.Name)
			}
			continue
		}

		// Determine systems for this MCP.
		systems := targetSystems
		if global {
			var err error
			systems, err = resolveGlobalSyncSystems(asset.KindMCP, targetSystems, lockedSystems(lockedMCP))
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %s: %v\n", lockedMCP.Name, err)
				result.errors++
				continue
			}
		} else if len(systems) == 0 {
			// Default: all MCP-capable systems detected in the folder.
			detected := system.DetectInFolder(targetDir)
			systems = filterMCPCapable(detected)
			if len(systems) == 0 {
				// Fall back to all MCP-capable systems.
				systems = filterMCPCapable(system.All())
			}
		}

		// Build asset and install.
		meta, ok := mcpInfo.MCP.Meta.(asset.MCPMeta)
		if !ok {
			result.errors++
			continue
		}
		currentHash := core.ComputeConfigHash(meta)
		configChanged := lockedConfigHash(lockedMCP) != "" && lockedConfigHash(lockedMCP) != currentHash
		a := asset.Asset{
			Kind:        asset.KindMCP,
			Name:        mcpInfo.MCP.Name,
			Description: mcpInfo.MCP.Description,
			Meta:        meta,
		}

		wrote := false
		for _, sys := range systems {
			if !sys.Supports(asset.KindMCP) {
				continue
			}
			err := sys.Install(a, targetDir, system.InstallOptions{Force: force || configChanged, Global: global})
			if err != nil {
				// Skip silently for already-exists.
				continue
			}
			wrote = true
		}

		if wrote {
			entry := lockedMCPEntry(lockedMCP.Name, mcpInfo.RegistryName, meta, global, systems)
			if err := addOrUpdateScopedAsset(targetDir, global, d, entry); err != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", err)
			}
			if !quiet {
				fmt.Fprintf(os.Stdout, "Installed: %s\n", lockedMCP.Name)
			}
			result.installed++
		} else {
			result.skipped++
		}

		for _, v := range lockedRequiredEnv(lockedMCP) {
			result.requiredEnv[v] = append(result.requiredEnv[v], lockedMCP.Name)
		}
	}

	return result, nil
}

// ---------------------------------------------------------------------------
// runAssetOutdated — show assets with available updates
// ---------------------------------------------------------------------------

func runAssetOutdated(cmd *cobra.Command, kind asset.Kind) error {
	d, err := newDeps()
	if err != nil {
		return err
	}

	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return err
	}

	jsonOutput := wantsJSON(cmd)

	lf, err := core.ReadLockFile(targetDir)
	if err != nil {
		return fmt.Errorf("reading lock file: %w", err)
	}
	if lf == nil {
		return fmt.Errorf("no duckrow.lock.json found in %s", targetDir)
	}

	lower := strings.ToLower(string(kind))
	if len(core.AssetsByKind(lf, kind)) == 0 {
		if jsonOutput {
			return writeJSON([]jsonUpdateInfo{})
		} else {
			fmt.Fprintf(os.Stdout, "Lock file has no %ss.\n", lower)
		}
		return nil
	}

	cfg, err := d.config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	rm := core.NewRegistryManager(d.config.RegistriesDir())
	rm.HydrateRegistryCommits(cfg.Registries, cfg.Settings.CloneURLOverrides)
	registryCommits := core.BuildRegistryCommitMap(cfg.Registries, rm)

	updates, err := core.CheckForUpdates(lf, kind, cfg.Settings.CloneURLOverrides, registryCommits)
	if err != nil {
		return fmt.Errorf("checking for updates: %w", err)
	}

	if jsonOutput {
		return writeJSON(updateInfoJSON(updates))
	}

	header := strings.ToUpper(lower[:1]) + lower[1:]
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "%s\tInstalled\tAvailable\tSource\n", header)

	for _, u := range updates {
		installed := core.TruncateCommit(u.InstalledCommit)
		available := "(up to date)"
		if u.HasUpdate {
			available = core.TruncateCommit(u.AvailableCommit)
		}
		source := truncateSource(u.Source)
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", u.Name, installed, available, source)
	}

	_ = w.Flush()
	return nil
}

// ---------------------------------------------------------------------------
// runAssetUpdate — update assets to the available commit
// ---------------------------------------------------------------------------

func runAssetUpdate(cmd *cobra.Command, args []string, kind asset.Kind) error {
	d, err := newDeps()
	if err != nil {
		return err
	}

	lower := strings.ToLower(string(kind))

	all, _ := cmd.Flags().GetBool("all")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOutput := wantsJSON(cmd)

	if len(args) == 0 && !all {
		article := "a"
		if strings.HasPrefix(lower, "a") || strings.HasPrefix(lower, "e") ||
			strings.HasPrefix(lower, "i") || strings.HasPrefix(lower, "o") ||
			strings.HasPrefix(lower, "u") {
			article = "an"
		}
		return fmt.Errorf("specify %s %s name or use --all\n\nUsage:\n  duckrow %s update <%s-name>\n  duckrow %s update --all",
			article, lower, lower, lower, lower)
	}

	targetSystems, err := resolveTargetSystems(cmd)
	if err != nil {
		return err
	}

	// Agents are rendered per-system and include non-universal systems
	// (e.g. Claude Code). Ensure all agent-capable systems are targeted
	// so updates are written everywhere, not just universal systems.
	if kind == asset.KindAgent && targetSystems == nil {
		targetSystems = filterAgentCapable(system.All())
	}

	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return err
	}

	lf, err := core.ReadLockFile(targetDir)
	if err != nil {
		return fmt.Errorf("reading lock file: %w", err)
	}
	if lf == nil {
		return fmt.Errorf("no duckrow.lock.json found in %s", targetDir)
	}

	cfg, err := d.config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	rm := core.NewRegistryManager(d.config.RegistriesDir())
	rm.HydrateRegistryCommits(cfg.Registries, cfg.Settings.CloneURLOverrides)
	registryCommits := core.BuildRegistryCommitMap(cfg.Registries, rm)

	// Determine which assets to check.
	var assetsToCheck *core.LockFile
	if all {
		assetsToCheck = lf
	} else {
		name := args[0]
		found := core.FindLockedAsset(lf, kind, name)
		if found == nil {
			return fmt.Errorf("%s %q not found in lock file", lower, name)
		}
		assetsToCheck = &core.LockFile{Assets: []asset.LockedAsset{*found}}
	}

	updates, err := core.CheckForUpdates(assetsToCheck, kind, cfg.Settings.CloneURLOverrides, registryCommits)
	if err != nil {
		return fmt.Errorf("checking for updates: %w", err)
	}

	orch := core.NewOrchestrator()
	var updated, skipped, errors int
	var changed []jsonUpdateInfo

	for _, u := range updates {
		if !u.HasUpdate {
			skipped++
			if dryRun && !jsonOutput {
				fmt.Fprintf(os.Stdout, "skip: %s (up to date)\n", u.Name)
			}
			continue
		}

		if dryRun {
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "update: %s %s -> %s\n", u.Name,
					core.TruncateCommit(u.InstalledCommit), core.TruncateCommit(u.AvailableCommit))
			}
			updated++
			changed = append(changed, updateInfoJSON([]core.UpdateInfo{u})[0])
			continue
		}

		// Find the lock entry for ref.
		lockEntry := core.FindLockedAsset(lf, kind, u.Name)
		if lockEntry == nil {
			fmt.Fprintf(os.Stderr, "Error: %s: lock entry not found\n", u.Name)
			errors++
			continue
		}

		host, owner, repo, subPath, parseErr := core.ParseLockSource(u.Source)
		if parseErr != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", u.Name, parseErr)
			errors++
			continue
		}

		cloneURL := fmt.Sprintf("https://%s/%s/%s.git", host, owner, repo)
		psource := &core.ParsedSource{
			Type:     core.SourceTypeGit,
			Host:     host,
			Owner:    owner,
			Repo:     repo,
			CloneURL: cloneURL,
			SubPath:  subPath,
			Ref:      lockEntry.Ref,
		}
		psource.ApplyCloneURLOverride(cfg.Settings.CloneURLOverrides)

		// Remove existing.
		if err := orch.RemoveAsset(kind, u.Name, targetDir, nil); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: removing: %v\n", u.Name, err)
			errors++
			continue
		}

		// Reinstall at available commit.
		installOpts := core.OrchestratorInstallOptions{
			TargetDir:     targetDir,
			TargetSystems: targetSystems,
			NameFilter:    u.Name,
			Commit:        u.AvailableCommit,
		}

		results, installErr := orch.InstallFromSource(psource, kind, installOpts)
		if installErr != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: installing: %v\n", u.Name, installErr)
			errors++
			continue
		}

		for _, r := range results {
			src := r.Asset.Source
			if src == "" {
				src = core.NormalizeSource(psource.Host, psource.Owner, psource.Repo, "")
			}
			entry := asset.LockedAsset{
				Kind:   kind,
				Name:   r.Asset.Name,
				Source: src,
				Commit: r.Commit,
				Ref:    r.Ref,
			}
			if lockErr := core.AddOrUpdateAsset(targetDir, entry); lockErr != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
			}
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "Updated: %s %s -> %s\n", r.Asset.Name,
					core.TruncateCommit(u.InstalledCommit), core.TruncateCommit(r.Commit))
			}
		}
		updated++
		changed = append(changed, updateInfoJSON([]core.UpdateInfo{u})[0])
	}

	if jsonOutput {
		if err := writeJSON(jsonResult{
			OK:        errors == 0,
			Action:    "update",
			Kind:      kind,
			TargetDir: targetDir,
			DryRun:    dryRun,
			Counts:    &jsonCounts{Updated: updated, Skipped: skipped, Errors: errors},
			Assets:    updateAssetsJSON(changed, kind),
		}); err != nil {
			return err
		}
		if errors > 0 {
			return fmt.Errorf("%d %s(s) failed to update", errors, lower)
		}
		return nil
	}

	fmt.Fprintf(os.Stdout, "\nUpdate: %d updated, %d up-to-date, %d errors\n", updated, skipped, errors)

	if errors > 0 {
		return fmt.Errorf("%d %s(s) failed to update", errors, lower)
	}
	return nil
}

// ---------------------------------------------------------------------------
// printRequiredEnvSummary — shared MCP env warning
// ---------------------------------------------------------------------------

func printRequiredEnvSummary(envMap map[string][]string) {
	if len(envMap) == 0 {
		return
	}

	var vars []string
	for v := range envMap {
		vars = append(vars, v)
	}
	sort.Strings(vars)

	fmt.Fprintln(os.Stdout, "\n! The following environment variables are required:")
	for _, v := range vars {
		mcps := envMap[v]
		fmt.Fprintf(os.Stdout, "  %s  (used by %s)\n", v, strings.Join(mcps, ", "))
	}
	fmt.Fprintln(os.Stdout, "\n  Add values to .env.duckrow or ~/.duckrow/.env.duckrow")
}

// ---------------------------------------------------------------------------
// Agent install / uninstall / list / sync
// ---------------------------------------------------------------------------

// installAgent handles agent-specific install logic.
// Agents can be installed from a direct git URL or by name from a registry.
func installAgent(
	orch *core.Orchestrator,
	cfg *core.Config,
	arg string,
	isURL bool,
	registryFilter string,
	targetDir string,
	targetSystems []system.System,
	noLock, force bool,
	jsonOutput bool,
	global bool,
	d *deps,
) error {
	var source *core.ParsedSource
	var registryCommit string
	var agentFilter string
	var registryName string
	var err error

	if isURL {
		if registryFilter != "" {
			return fmt.Errorf("--registry cannot be used with a direct URL source")
		}
		source, err = core.ParseSource(arg)
		if err != nil {
			return fmt.Errorf("invalid source: %w", err)
		}
	} else {
		rm := core.NewRegistryManager(d.config.RegistriesDir())
		entry, regName, findErr := rm.FindAsset(cfg.Registries, asset.KindAgent, arg)
		if findErr != nil {
			return findErr
		}
		source, err = core.ParseSource(entry.Source)
		if err != nil {
			return fmt.Errorf("invalid agent source in registry: %w", err)
		}
		agentFilter = entry.Name
		registryCommit = entry.Commit
		registryName = regName
	}

	source.ApplyCloneURLOverride(cfg.Settings.CloneURLOverrides)

	// Resolve target systems for agents.
	if global {
		// Already resolved before dispatch.
	} else if targetSystems == nil {
		// Default: all agent-capable systems detected in the folder.
		detected := system.DetectInFolder(targetDir)
		targetSystems = filterAgentCapable(detected)
		if len(targetSystems) == 0 {
			// Fall back to all agent-capable systems.
			targetSystems = filterAgentCapable(system.All())
		}
	} else {
		targetSystems = filterAgentCapable(targetSystems)
		if len(targetSystems) == 0 {
			return fmt.Errorf("none of the specified systems support agents")
		}
	}

	if registryName != "" && !jsonOutput {
		fmt.Fprintf(os.Stdout, "Installing agent %q from registry %q...\n\n", arg, registryName)
	}

	results, err := orch.InstallFromSource(source, asset.KindAgent, core.OrchestratorInstallOptions{
		TargetDir:     targetDir,
		TargetSystems: targetSystems,
		NameFilter:    agentFilter,
		Commit:        registryCommit,
		Force:         force,
		Global:        global,
	})
	if err != nil {
		return err
	}

	// Read existing lock for source-change warnings.
	var existingLock *core.LockFile
	if !noLock {
		if global {
			existingLock, _ = core.ReadGlobalLockFile(d.config.ConfigDir())
		} else {
			existingLock, _ = core.ReadLockFile(targetDir)
		}
	}

	if !jsonOutput {
		fmt.Fprintln(os.Stdout, "Wrote agent files to:")
	}
	jsonAssets := make([]jsonAsset, 0, len(results))
	lockUpdated := false
	for _, r := range results {
		for _, sysName := range r.Systems {
			sys, ok := system.ByName(sysName)
			if !ok {
				continue
			}
			agentDir := sys.AssetDir(asset.KindAgent, targetDir)
			relPath := filepath.Join(agentDir, r.Asset.Name+".md")
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "  + %-40s (%s)\n", relPath, sys.DisplayName())
			}
		}

		if !noLock && r.Commit != "" {
			src := r.Asset.Source
			if src == "" {
				src = core.NormalizeSource(source.Host, source.Owner, source.Repo, "")
			}

			// Warn if source changed.
			if existingLock != nil {
				for _, existing := range core.AssetsByKind(existingLock, asset.KindAgent) {
					if existing.Name == r.Asset.Name && existing.Source != src {
						fmt.Fprintf(os.Stderr, "Warning: agent %q source changed from %q to %q\n",
							r.Asset.Name, existing.Source, src)
					}
				}
			}

			entry := asset.LockedAsset{
				Kind:   asset.KindAgent,
				Name:   r.Asset.Name,
				Source: src,
				Commit: r.Commit,
				Ref:    r.Ref,
			}
			if global {
				entry.Data = map[string]any{"systems": r.Systems}
			}
			var lockErr error
			if global {
				lockErr = core.AddOrUpdateGlobalAsset(d.config.ConfigDir(), entry)
			} else {
				lockErr = core.AddOrUpdateAsset(targetDir, entry)
			}
			if lockErr != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
			} else {
				lockUpdated = true
				if !jsonOutput {
					fmt.Fprintf(os.Stdout, "\nUpdated %s\n", lockFileDisplayName(global))
				}
			}
		} else if !noLock && r.Commit == "" {
			fmt.Fprintf(os.Stderr, "Warning: could not determine commit for %q; not pinned in lock file\n", r.Asset.Name)
		}
		jsonAssets = append(jsonAssets, orchestratorResultJSON(r))
	}

	if jsonOutput {
		return writeJSON(jsonResult{
			OK:          true,
			Action:      "install",
			Kind:        asset.KindAgent,
			TargetDir:   targetDir,
			Global:      global,
			LockUpdated: lockUpdated,
			Counts:      &jsonCounts{Installed: len(results)},
			Assets:      jsonAssets,
		})
	}

	if len(results) == 1 {
		fmt.Fprintf(os.Stdout, "\nAgent %q installed successfully.\n", results[0].Asset.Name)
	}
	return nil
}

// uninstallAgent handles agent-specific uninstall logic.
func uninstallAgent(orch *core.Orchestrator, targetDir string, args []string, all, noLock, jsonOutput bool, global bool, d *deps) ([]string, error) {
	if global {
		return uninstallGlobalFileAsset(asset.KindAgent, targetDir, args, all, noLock, jsonOutput, d)
	}
	if all {
		// Scan to find all installed agents, then remove each.
		allInstalled, err := orch.ScanFolder(targetDir)
		if err != nil {
			return nil, fmt.Errorf("scanning folder: %w", err)
		}
		agents := allInstalled[asset.KindAgent]
		if len(agents) == 0 {
			if !jsonOutput {
				fmt.Fprintln(os.Stdout, "No agents installed.")
			}
			return nil, nil
		}

		// Deduplicate by name (agents appear per-system).
		seen := make(map[string]bool)
		var uniqueNames []string
		for _, a := range agents {
			if !seen[a.Name] {
				seen[a.Name] = true
				uniqueNames = append(uniqueNames, a.Name)
			}
		}

		for _, name := range uniqueNames {
			if err := orch.RemoveAsset(asset.KindAgent, name, targetDir, nil); err != nil {
				return nil, fmt.Errorf("removing %q: %w", name, err)
			}
			if !jsonOutput {
				fmt.Fprintf(os.Stdout, "Removed: %s\n", name)
			}
		}
		if !jsonOutput {
			fmt.Fprintf(os.Stdout, "\nRemoved %d agent(s).\n", len(uniqueNames))
		}

		if !noLock {
			for _, name := range uniqueNames {
				if lockErr := core.RemoveAssetEntry(targetDir, asset.KindAgent, name); lockErr != nil {
					fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
				}
			}
		}
		return uniqueNames, nil
	}

	// Single agent uninstall.
	name := args[0]

	// Verify the agent exists in at least one system before removing.
	filename := name + ".md"
	found := false
	for _, sys := range system.Supporting(asset.KindAgent) {
		agentDir := sys.AssetDir(asset.KindAgent, targetDir)
		if agentDir == "" {
			continue
		}
		agentPath := filepath.Join(agentDir, filename)
		if _, statErr := os.Stat(agentPath); statErr == nil {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("agent %q not found in %s", name, targetDir)
	}

	if !jsonOutput {
		fmt.Fprintf(os.Stdout, "Removing agent %q...\n\n", name)
	}

	if err := orch.RemoveAsset(asset.KindAgent, name, targetDir, nil); err != nil {
		return nil, err
	}

	// Show which systems the agent was removed from.
	if !jsonOutput {
		fmt.Fprintln(os.Stdout, "Removed from:")
		for _, sys := range system.Supporting(asset.KindAgent) {
			agentDir := sys.AssetDir(asset.KindAgent, targetDir)
			relPath := filepath.Join(agentDir, name+".md")
			fmt.Fprintf(os.Stdout, "  - %-40s (%s)\n", relPath, sys.DisplayName())
		}
	}

	if !noLock {
		if lockErr := core.RemoveAssetEntry(targetDir, asset.KindAgent, name); lockErr != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to update lock file: %v\n", lockErr)
		} else {
			if !jsonOutput {
				fmt.Fprintln(os.Stdout, "\nUpdated duckrow.lock.json")
			}
		}
	}

	if !jsonOutput {
		fmt.Fprintf(os.Stdout, "\nAgent %q removed.\n", name)
	}
	return []string{name}, nil
}

// listAgents lists installed agents with their system associations.
func listAgents(targetDir string, jsonOutput bool) error {
	// Scan each agent-capable system individually to build system lists.
	agentMap := make(map[string]*jsonAsset) // name -> info
	var order []string

	for _, sys := range system.Supporting(asset.KindAgent) {
		installed, err := sys.Scan(asset.KindAgent, targetDir)
		if err != nil {
			continue
		}
		for _, a := range installed {
			info, ok := agentMap[a.Name]
			if !ok {
				info = &jsonAsset{
					Kind:        asset.KindAgent,
					Name:        a.Name,
					Description: a.Description,
				}
				agentMap[a.Name] = info
				order = append(order, a.Name)
			}
			info.Systems = append(info.Systems, sys.DisplayName())
		}
	}

	if len(agentMap) == 0 {
		if jsonOutput {
			fmt.Fprintln(os.Stdout, "[]")
		} else {
			fmt.Fprintln(os.Stdout, "No agents installed.")
		}
		return nil
	}

	// Build sorted list.
	agents := make([]jsonAsset, 0, len(order))
	for _, name := range order {
		agents = append(agents, *agentMap[name])
	}

	if jsonOutput {
		return writeJSON(agents)
	}

	for _, a := range agents {
		fmt.Fprintf(os.Stdout, "%-20s %-35s [%s]\n", a.Name, a.Description, joinStrings(a.Systems))
	}
	return nil
}

// syncAgents restores agent files from the lock file.
func syncAgents(
	lf *core.LockFile,
	cfg *core.Config,
	targetDir string,
	targetSystems []system.System,
	dryRun, force, quiet bool,
	global bool,
) (*assetSyncResult, error) {
	res := &assetSyncResult{}

	lockedAgents := core.AssetsByKind(lf, asset.KindAgent)
	if len(lockedAgents) == 0 {
		return res, nil
	}

	orch := core.NewOrchestrator()

	// Resolve target systems for agents.
	// Unlike skills, agents don't have a canonical location — they're rendered
	// per-system. During sync we always target all agent-capable systems so
	// that files are restored for every system, regardless of which system
	// directories currently exist on disk.
	if global {
		// Resolved per lock entry below so the original install target is preserved.
	} else if targetSystems == nil {
		targetSystems = filterAgentCapable(system.All())
	} else {
		targetSystems = filterAgentCapable(targetSystems)
	}

	for _, agent := range lockedAgents {
		systemsForAsset := targetSystems
		if global {
			var err error
			systemsForAsset, err = resolveGlobalSyncSystems(asset.KindAgent, targetSystems, lockedSystems(agent))
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %s: %v\n", agent.Name, err)
				res.errors++
				continue
			}
		}
		// Check if agent file already exists in any target system.
		if !force {
			if global {
				systemsForAsset = missingGlobalSystems(asset.KindAgent, agent.Name, systemsForAsset)
				if len(systemsForAsset) == 0 {
					res.skipped++
					if dryRun && !quiet {
						fmt.Fprintf(os.Stdout, "skip: %s (already installed)\n", agent.Name)
					}
					continue
				}
			} else if anyAgentExists(agent.Name, targetDir, systemsForAsset) {
				res.skipped++
				if dryRun && !quiet {
					fmt.Fprintf(os.Stdout, "skip: %s (already installed)\n", agent.Name)
				}
				continue
			}
		}

		if dryRun {
			if !quiet {
				fmt.Fprintf(os.Stdout, "install: %s (commit %s)\n", agent.Name, core.TruncateCommit(agent.Commit))
			}
			res.installed++
			continue
		}

		host, owner, repo, subPath, parseErr := core.ParseLockSource(agent.Source)
		if parseErr != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", agent.Name, parseErr)
			res.errors++
			continue
		}

		cloneURL := fmt.Sprintf("https://%s/%s/%s.git", host, owner, repo)
		psource := &core.ParsedSource{
			Type:     core.SourceTypeGit,
			Host:     host,
			Owner:    owner,
			Repo:     repo,
			CloneURL: cloneURL,
			SubPath:  subPath,
		}
		psource.ApplyCloneURLOverride(cfg.Settings.CloneURLOverrides)

		_, installErr := orch.InstallFromSource(psource, asset.KindAgent, core.OrchestratorInstallOptions{
			TargetDir:     targetDir,
			TargetSystems: systemsForAsset,
			NameFilter:    agent.Name,
			Commit:        agent.Commit,
			Force:         force,
			Global:        global,
		})
		if installErr != nil {
			fmt.Fprintf(os.Stderr, "Error: %s: %v\n", agent.Name, installErr)
			res.errors++
			continue
		}

		if !quiet {
			fmt.Fprintf(os.Stdout, "Installed: %s\n", agent.Name)
		}
		res.installed++
	}

	return res, nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// filterAgentCapable returns only systems that support agents.
func filterAgentCapable(systems []system.System) []system.System {
	var result []system.System
	for _, s := range systems {
		if s.Supports(asset.KindAgent) {
			result = append(result, s)
		}
	}
	return result
}

// filterMCPCapable returns only systems that support MCP.
func filterMCPCapable(systems []system.System) []system.System {
	var result []system.System
	for _, s := range systems {
		if s.Supports(asset.KindMCP) {
			result = append(result, s)
		}
	}
	return result
}

func filterKindCapable(kind asset.Kind, systems []system.System) []system.System {
	switch kind {
	case asset.KindMCP:
		return filterMCPCapable(systems)
	case asset.KindAgent:
		return filterAgentCapable(systems)
	default:
		var result []system.System
		for _, s := range systems {
			if s.Supports(kind) {
				result = append(result, s)
			}
		}
		return result
	}
}

func filterGlobalCapable(kind asset.Kind, systems []system.System) []system.System {
	compatible := filterKindCapable(kind, systems)
	result := make([]system.System, 0, len(compatible))
	for _, sys := range compatible {
		if hasGlobalPath(kind, sys) {
			result = append(result, sys)
		}
	}
	return result
}

func hasGlobalPath(kind asset.Kind, sys system.System) bool {
	switch kind {
	case asset.KindSkill:
		type globalSkillPath interface{ HasGlobalSkillDir() bool }
		p, ok := sys.(globalSkillPath)
		return ok && p.HasGlobalSkillDir()
	case asset.KindAgent:
		type globalAgentPath interface{ HasGlobalAgentDir() bool }
		p, ok := sys.(globalAgentPath)
		return ok && p.HasGlobalAgentDir()
	case asset.KindMCP:
		type globalMCPPath interface{ HasGlobalMCPConfigPath() bool }
		p, ok := sys.(globalMCPPath)
		return ok && p.HasGlobalMCPConfigPath()
	default:
		return false
	}
}

func resolveGlobalTargetSystems(kind asset.Kind, explicit []system.System) ([]system.System, error) {
	if explicit != nil {
		targets := filterGlobalCapable(kind, explicit)
		if len(targets) == 0 {
			return nil, fmt.Errorf("none of the specified systems support global %s", kind)
		}
		return targets, nil
	}

	targets := filterGlobalCapable(kind, system.Detect())
	if len(targets) == 0 {
		return nil, fmt.Errorf("no compatible systems detected for global %s install; specify systems with --systems", kind)
	}
	return targets, nil
}

func resolveGlobalSyncSystems(kind asset.Kind, explicit []system.System, locked []string) ([]system.System, error) {
	if explicit != nil {
		return resolveGlobalTargetSystems(kind, explicit)
	}
	if len(locked) > 0 {
		systems, err := system.ByNames(locked)
		if err != nil {
			return nil, err
		}
		return filterKindCapable(kind, systems), nil
	}
	return resolveGlobalTargetSystems(kind, nil)
}

func missingGlobalSystems(kind asset.Kind, name string, systems []system.System) []system.System {
	missing := make([]system.System, 0, len(systems))
	for _, sys := range systems {
		path := globalAssetPath(kind, name, sys)
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); os.IsNotExist(err) {
			missing = append(missing, sys)
		}
	}
	return missing
}

func globalAssetPath(kind asset.Kind, name string, sys system.System) string {
	switch kind {
	case asset.KindSkill:
		return filepath.Join(sys.AssetDir(asset.KindSkill, ""), sanitizeAssetName(name), "SKILL.md")
	case asset.KindAgent:
		return filepath.Join(sys.AssetDir(asset.KindAgent, ""), sanitizeAssetName(name)+".md")
	default:
		return ""
	}
}

func anyAgentExists(name string, targetDir string, systems []system.System) bool {
	filename := sanitizeAssetName(name) + ".md"
	for _, sys := range systems {
		agentDir := sys.AssetDir(asset.KindAgent, targetDir)
		if agentDir == "" {
			continue
		}
		agentPath := filepath.Join(agentDir, filename)
		if _, statErr := os.Stat(agentPath); statErr == nil {
			return true
		}
	}
	return false
}

func sanitizeAssetName(name string) string {
	name = strings.ToLower(name)
	var result []byte
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			result = append(result, c)
		} else {
			result = append(result, '-')
		}
	}
	name = strings.Trim(string(result), "-.")
	if len(name) > 255 {
		name = name[:255]
	}
	if name == "" {
		name = "unnamed-skill"
	}
	return name
}

func readScopedLock(targetDir string, global bool, d *deps) (*core.LockFile, error) {
	if global {
		return core.ReadGlobalLockFile(d.config.ConfigDir())
	}
	return core.ReadLockFile(targetDir)
}

func removeScopedAssetEntry(targetDir string, global bool, d *deps, kind asset.Kind, name string) error {
	if global {
		return core.RemoveGlobalAssetEntry(d.config.ConfigDir(), kind, name)
	}
	return core.RemoveAssetEntry(targetDir, kind, name)
}

func addOrUpdateScopedAsset(targetDir string, global bool, d *deps, entry asset.LockedAsset) error {
	if global {
		return core.AddOrUpdateGlobalAsset(d.config.ConfigDir(), entry)
	}
	return core.AddOrUpdateAsset(targetDir, entry)
}

func lockFileDisplayName(global bool) string {
	if global {
		return "global.lock.json"
	}
	return "duckrow.lock.json"
}

func listLockedAssets(targetDir string, global bool, d *deps, kind asset.Kind, jsonOutput bool) error {
	lf, _ := readScopedLock(targetDir, global, d)
	locked := core.AssetsByKind(lf, kind)
	if len(locked) == 0 {
		if jsonOutput {
			return writeJSON([]jsonAsset{})
		}
		handler, _ := asset.Get(kind)
		fmt.Fprintf(os.Stdout, "No %ss installed.\n", strings.ToLower(handler.DisplayName()))
		return nil
	}
	assets := make([]jsonAsset, 0, len(locked))
	for _, a := range locked {
		assets = append(assets, lockedAssetJSON(a))
	}
	if jsonOutput {
		return writeJSON(assets)
	}
	for _, a := range assets {
		fmt.Fprintf(os.Stdout, "%s\n", a.Name)
	}
	return nil
}

// deduplicateSystems removes duplicate systems by name.
func deduplicateSystems(systems []system.System) []system.System {
	seen := make(map[string]bool)
	var result []system.System
	for _, s := range systems {
		if !seen[s.Name()] {
			result = append(result, s)
			seen[s.Name()] = true
		}
	}
	return result
}

// resolveMCPConfigPathFromSystem returns the project-relative MCP config path
// for a system, checking the alternative path first.
func resolveMCPConfigPathFromSystem(sys system.System, projectDir string, global bool) string {
	if global {
		type globalConfigPathResolver interface {
			ResolveGlobalMCPConfigPath() string
		}
		if r, ok := sys.(globalConfigPathResolver); ok {
			return r.ResolveGlobalMCPConfigPath()
		}
		return ""
	}
	type configPathResolver interface {
		ResolveMCPConfigPathRel(projectDir string) string
	}
	if r, ok := sys.(configPathResolver); ok {
		return r.ResolveMCPConfigPathRel(projectDir)
	}
	return ""
}
