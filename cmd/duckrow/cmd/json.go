package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/barysiuk/duckrow/internal/core"
	"github.com/barysiuk/duckrow/internal/core/asset"
	"github.com/barysiuk/duckrow/internal/core/system"
	"github.com/spf13/cobra"
)

type jsonResult struct {
	OK          bool                `json:"ok"`
	Action      string              `json:"action,omitempty"`
	Kind        asset.Kind          `json:"kind,omitempty"`
	TargetDir   string              `json:"targetDir,omitempty"`
	Global      bool                `json:"global,omitempty"`
	DryRun      bool                `json:"dryRun,omitempty"`
	LockUpdated bool                `json:"lockUpdated,omitempty"`
	Counts      *jsonCounts         `json:"counts,omitempty"`
	Assets      []jsonAsset         `json:"assets,omitempty"`
	Kinds       []jsonKindResult    `json:"kinds,omitempty"`
	Systems     []jsonSystemResult  `json:"systems,omitempty"`
	Folders     []jsonFolder        `json:"folders,omitempty"`
	Registries  []jsonRegistry      `json:"registries,omitempty"`
	RequiredEnv map[string][]string `json:"requiredEnv,omitempty"`
	Status      *jsonStatus         `json:"status,omitempty"`
	Version     *jsonVersion        `json:"version,omitempty"`
}

type jsonCounts struct {
	Installed int `json:"installed,omitempty"`
	Updated   int `json:"updated,omitempty"`
	Removed   int `json:"removed,omitempty"`
	Skipped   int `json:"skipped,omitempty"`
	Errors    int `json:"errors,omitempty"`
}

type jsonAsset struct {
	Kind        asset.Kind `json:"kind,omitempty"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Author      string     `json:"author,omitempty"`
	Path        string     `json:"path,omitempty"`
	Source      string     `json:"source,omitempty"`
	Commit      string     `json:"commit,omitempty"`
	Ref         string     `json:"ref,omitempty"`
	Systems     []string   `json:"systems,omitempty"`
	Registry    string     `json:"registry,omitempty"`
	ConfigHash  string     `json:"configHash,omitempty"`
	RequiredEnv []string   `json:"requiredEnv,omitempty"`
}

type jsonSystemResult struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Path        string `json:"path,omitempty"`
	Status      string `json:"status"`
}

type jsonKindResult struct {
	Kind   asset.Kind `json:"kind"`
	Counts jsonCounts `json:"counts"`
}

type jsonFolder struct {
	Path string `json:"path"`
}

type jsonRegistry struct {
	Name        string      `json:"name"`
	Repo        string      `json:"repo"`
	Description string      `json:"description,omitempty"`
	Assets      jsonSummary `json:"assets,omitempty"`
	Status      string      `json:"status,omitempty"`
	Error       string      `json:"error,omitempty"`
}

type jsonSummary struct {
	Skills int `json:"skills,omitempty"`
	MCPs   int `json:"mcps,omitempty"`
	Agents int `json:"agents,omitempty"`
}

type jsonVersion struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

type jsonStatus struct {
	Folder  string                 `json:"folder"`
	Tracked bool                   `json:"tracked"`
	Systems []string               `json:"systems,omitempty"`
	Assets  map[string][]jsonAsset `json:"assets"`
}

type jsonUpdateInfo struct {
	Name      string `json:"name"`
	Source    string `json:"source"`
	Installed string `json:"installed"`
	Available string `json:"available"`
	HasUpdate bool   `json:"hasUpdate"`
}

func addJSONFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("json", false, "Output as JSON")
}

func wantsJSON(cmd *cobra.Command) bool {
	if cmd.Flags().Lookup("json") == nil {
		return false
	}
	v, _ := cmd.Flags().GetBool("json")
	return v
}

func writeJSON(v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling JSON: %w", err)
	}
	fmt.Fprintln(os.Stdout, string(data))
	return nil
}

func installedAssetJSON(a asset.InstalledAsset) jsonAsset {
	return jsonAsset{
		Kind:        a.Kind,
		Name:        a.Name,
		Description: a.Description,
		Author:      a.Author,
		Path:        a.Path,
	}
}

func lockedAssetJSON(a asset.LockedAsset) jsonAsset {
	j := jsonAsset{
		Kind:   a.Kind,
		Name:   a.Name,
		Source: a.Source,
		Commit: a.Commit,
		Ref:    a.Ref,
	}
	if v, ok := a.Data["registry"].(string); ok {
		j.Registry = v
	}
	if v, ok := a.Data["configHash"].(string); ok {
		j.ConfigHash = v
	}
	j.Systems = lockedSystems(a)
	j.RequiredEnv = lockedRequiredEnv(a)
	return j
}

func orchestratorResultJSON(r core.OrchestratorInstallResult) jsonAsset {
	return jsonAsset{
		Kind:        r.Asset.Kind,
		Name:        r.Asset.Name,
		Description: r.Asset.Description,
		Path:        r.Asset.PreparedPath,
		Source:      r.Asset.Source,
		Commit:      r.Commit,
		Ref:         r.Ref,
		Systems:     r.Systems,
	}
}

func systemsJSON(systems []system.System) []string {
	names := make([]string, 0, len(systems))
	for _, s := range systems {
		names = append(names, s.DisplayName())
	}
	sort.Strings(names)
	return names
}

func countSystemStatus(results []jsonSystemResult, status string) int {
	count := 0
	for _, r := range results {
		if r.Status == status {
			count++
		}
	}
	return count
}

func uninstallResultJSON(kind asset.Kind, targetDir string, lockUpdated bool, names []string) jsonResult {
	assets := make([]jsonAsset, 0, len(names))
	for _, name := range names {
		assets = append(assets, jsonAsset{Kind: kind, Name: name})
	}
	return jsonResult{
		OK:          true,
		Action:      "uninstall",
		Kind:        kind,
		TargetDir:   targetDir,
		LockUpdated: lockUpdated,
		Counts:      &jsonCounts{Removed: len(names)},
		Assets:      assets,
	}
}

func uninstallResultJSONScoped(kind asset.Kind, targetDir string, global bool, lockUpdated bool, names []string) jsonResult {
	result := uninstallResultJSON(kind, targetDir, lockUpdated, names)
	result.Global = global
	return result
}

func lockedSystems(locked asset.LockedAsset) []string {
	if locked.Data == nil {
		return nil
	}
	if systems, ok := locked.Data["systems"]; ok {
		switch v := systems.(type) {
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

func updateInfoJSON(updates []core.UpdateInfo) []jsonUpdateInfo {
	result := make([]jsonUpdateInfo, 0, len(updates))
	for _, u := range updates {
		result = append(result, jsonUpdateInfo{
			Name:      u.Name,
			Source:    u.Source,
			Installed: u.InstalledCommit,
			Available: u.AvailableCommit,
			HasUpdate: u.HasUpdate,
		})
	}
	return result
}

func updateAssetsJSON(updates []jsonUpdateInfo, kind asset.Kind) []jsonAsset {
	assets := make([]jsonAsset, 0, len(updates))
	for _, u := range updates {
		assets = append(assets, jsonAsset{
			Kind:   kind,
			Name:   u.Name,
			Source: u.Source,
			Commit: u.Available,
		})
	}
	return assets
}

func registryJSON(reg core.Registry, manifest *core.RegistryManifest, status string, errText string) jsonRegistry {
	j := jsonRegistry{
		Name:   reg.Name,
		Repo:   reg.Repo,
		Status: status,
		Error:  errText,
	}
	if manifest == nil {
		return j
	}
	j.Name = manifest.Name
	j.Description = manifest.Description
	parsed, err := core.ParseManifest(manifest)
	if err != nil {
		j.Status = "error"
		j.Error = err.Error()
		return j
	}
	j.Assets = jsonSummary{
		Skills: len(parsed.Entries[asset.KindSkill]),
		MCPs:   len(parsed.Entries[asset.KindMCP]),
		Agents: len(parsed.Entries[asset.KindAgent]),
	}
	return j
}
