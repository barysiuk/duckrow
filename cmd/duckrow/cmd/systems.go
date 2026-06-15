package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/barysiuk/duckrow/internal/core/asset"
	"github.com/barysiuk/duckrow/internal/core/system"
	"github.com/spf13/cobra"
)

type systemsListResult struct {
	OK        bool                 `json:"ok"`
	Action    string               `json:"action"`
	Kind      asset.Kind           `json:"kind,omitempty"`
	TargetDir string               `json:"targetDir,omitempty"`
	Global    bool                 `json:"global,omitempty"`
	Systems   []jsonDetectedSystem `json:"systems"`
}

type jsonDetectedSystem struct {
	Name           string            `json:"name"`
	DisplayName    string            `json:"displayName"`
	Detected       bool              `json:"detected"`
	Active         bool              `json:"active,omitempty"`
	Targetable     bool              `json:"targetable"`
	SupportedKinds []asset.Kind      `json:"supportedKinds"`
	Signals        []string          `json:"signals,omitempty"`
	Paths          map[string]string `json:"paths,omitempty"`
}

var systemsCmd = &cobra.Command{
	Use:   "systems",
	Short: "List AI systems detected by Duckrow",
}

var systemsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List detected supported systems",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSystemsList(cmd)
	},
}

func init() {
	systemsListCmd.Flags().StringP("dir", "d", "", "Target directory (default: current directory)")
	systemsListCmd.Flags().Bool("global", false, "List user/global system installations")
	systemsListCmd.Flags().String("kind", "", "Filter by asset kind (skill, mcp, agent)")
	addJSONFlag(systemsListCmd)
	systemsCmd.AddCommand(systemsListCmd)
	rootCmd.AddCommand(systemsCmd)
}

func runSystemsList(cmd *cobra.Command) error {
	if err := validateScopeFlags(cmd); err != nil {
		return err
	}
	global := isGlobalScope(cmd)
	kind, err := systemsListKind(cmd)
	if err != nil {
		return err
	}
	targetDir, err := resolveTargetDir(cmd)
	if err != nil {
		return err
	}

	var detected []system.System
	if global {
		detected = system.Detect()
	} else {
		detected = system.DetectInFolder(targetDir)
	}

	items := make([]jsonDetectedSystem, 0, len(detected))
	for _, sys := range detected {
		if kind != "" && !sys.Supports(kind) {
			continue
		}
		if global && kind != "" && !isGlobalCapableForKind(sys, kind) {
			continue
		}
		item := detectedSystemJSON(sys, targetDir, global, kind)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })

	result := systemsListResult{
		OK:        true,
		Action:    "systems.list",
		Kind:      kind,
		TargetDir: targetDir,
		Global:    global,
		Systems:   items,
	}
	if global {
		result.TargetDir = ""
	}
	if wantsJSON(cmd) {
		return writeJSON(result)
	}
	return printSystemsList(result)
}

func systemsListKind(cmd *cobra.Command) (asset.Kind, error) {
	flag, _ := cmd.Flags().GetString("kind")
	if flag == "" {
		return "", nil
	}
	kind := asset.Kind(strings.TrimSpace(flag))
	for _, known := range asset.Kinds() {
		if kind == known {
			return kind, nil
		}
	}
	return "", fmt.Errorf("unknown asset kind %q; available: %s", flag, strings.Join(assetKindNames(), ", "))
}

func assetKindNames() []string {
	kinds := asset.Kinds()
	names := make([]string, len(kinds))
	for i, kind := range kinds {
		names[i] = string(kind)
	}
	return names
}

func detectedSystemJSON(sys system.System, targetDir string, global bool, kind asset.Kind) jsonDetectedSystem {
	active := false
	if !global {
		active = sys.IsActiveInFolder(targetDir)
	}
	return jsonDetectedSystem{
		Name:           sys.Name(),
		DisplayName:    sys.DisplayName(),
		Detected:       true,
		Active:         active,
		Targetable:     kind == "" || !global || isGlobalCapableForKind(sys, kind),
		SupportedKinds: sys.SupportedKinds(),
		Signals:        systemSignals(sys, targetDir, global),
		Paths:          systemPaths(sys, targetDir, global, kind),
	}
}

func systemSignals(sys system.System, targetDir string, global bool) []string {
	if global {
		type detectPathProvider interface{ DetectPaths() []string }
		if p, ok := sys.(detectPathProvider); ok {
			return p.DetectPaths()
		}
		return nil
	}
	signals := make([]string, 0, len(sys.DetectionSignals()))
	for _, sig := range sys.DetectionSignals() {
		signals = append(signals, filepath.Join(targetDir, sig))
	}
	return signals
}

func systemPaths(sys system.System, targetDir string, global bool, kind asset.Kind) map[string]string {
	paths := map[string]string{}
	add := func(key, value string) {
		if value != "" {
			paths[key] = value
		}
	}
	if kind == "" || kind == asset.KindSkill {
		add("skills", sys.AssetDir(asset.KindSkill, scopeDir(targetDir, global)))
	}
	if kind == "" || kind == asset.KindAgent {
		add("agents", sys.AssetDir(asset.KindAgent, scopeDir(targetDir, global)))
	}
	if kind == "" || kind == asset.KindMCP {
		add("mcpConfig", resolveMCPConfigPathFromSystem(sys, scopeDir(targetDir, global), global))
	}
	if len(paths) == 0 {
		return nil
	}
	return paths
}

func scopeDir(targetDir string, global bool) string {
	if global {
		return ""
	}
	return targetDir
}

func isGlobalCapableForKind(sys system.System, kind asset.Kind) bool {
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

func printSystemsList(result systemsListResult) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "NAME\tDISPLAY\tKINDS"); err != nil {
		return err
	}
	for _, sys := range result.Systems {
		kinds := make([]string, len(sys.SupportedKinds))
		for i, kind := range sys.SupportedKinds {
			kinds[i] = string(kind)
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\n", sys.Name, sys.DisplayName, strings.Join(kinds, ",")); err != nil {
			return err
		}
	}
	return w.Flush()
}
