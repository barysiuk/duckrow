package system

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/barysiuk/duckrow/internal/core/asset"
)

// Install overrides BaseSystem to produce Gemini-specific remote MCP keys.
func (g *GeminiCLI) Install(a asset.Asset, projectDir string, opts InstallOptions) error {
	if a.Kind == asset.KindMCP {
		return g.installMCPGemini(a, projectDir, opts)
	}
	return g.BaseSystem.Install(a, projectDir, opts)
}

func (g *GeminiCLI) installMCPGemini(a asset.Asset, projectDir string, opts InstallOptions) error {
	if opts.Global && !g.HasGlobalMCPConfigPath() {
		return fmt.Errorf("system %s does not support global MCP configuration", g.displayName)
	}
	meta, ok := a.Meta.(asset.MCPMeta)
	if !ok {
		return fmt.Errorf("expected MCPMeta, got %T", a.Meta)
	}
	configPath := g.resolveMCPConfigPath(projectDir, opts.Global)
	content, err := readConfigFile(configPath)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	if content == "" {
		content = "{}"
	}
	root, err := parseJSONC(content)
	if err != nil {
		return err
	}
	entryPtr := "/" + jsonPointerEscape(g.mcpConfigKey) + "/" + jsonPointerEscape(a.Name)
	if root.Find(entryPtr) != nil && !opts.Force {
		return ErrAlreadyExists
	}
	value, err := geminiMCPValue(a.Name, meta, opts.Global)
	if err != nil {
		return err
	}
	return g.patchAndWrite(root, entryPtr, value, configPath)
}

func geminiMCPValue(name string, meta asset.MCPMeta, global bool) (string, error) {
	var value map[string]any
	if meta.IsStdio() {
		args := []string{"env", "--mcp", name, "--"}
		if global {
			args = []string{"env", "--global", "--mcp", name, "--"}
		}
		args = append(args, meta.Command)
		args = append(args, meta.Args...)
		value = map[string]any{
			"command": "duckrow",
			"args":    args,
		}
	} else {
		key := "httpUrl"
		if meta.Transport == "sse" {
			key = "url"
		}
		value = map[string]any{key: meta.URL}
	}
	data, err := json.MarshalIndent(value, "\t\t", "\t")
	if err != nil {
		return "", fmt.Errorf("marshaling Gemini MCP config: %w", err)
	}
	return string(data), nil
}

func (g *GeminiCLI) Remove(kind asset.Kind, name string, projectDir string) error {
	if kind == asset.KindMCP {
		return g.removeMCPGemini(name, projectDir)
	}
	return g.BaseSystem.Remove(kind, name, projectDir)
}

func (g *GeminiCLI) removeMCPGemini(name string, projectDir string) error {
	if projectDir == "" && !g.HasGlobalMCPConfigPath() {
		return nil
	}
	configPath := g.resolveMCPConfigPath(projectDir, projectDir == "")
	content, err := readConfigFile(configPath)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	if content == "" {
		return nil
	}
	root, err := parseJSONC(content)
	if err != nil {
		return err
	}
	entryPtr := "/" + jsonPointerEscape(g.mcpConfigKey) + "/" + jsonPointerEscape(name)
	if root.Find(entryPtr) == nil {
		return nil
	}
	patch := fmt.Sprintf(`[{"op":"remove","path":%q}]`, entryPtr)
	if err := root.Patch([]byte(patch)); err != nil {
		return fmt.Errorf("removing MCP entry: %w", err)
	}
	output := g.finalizeConfig(root)
	if string(output) == "{}" || string(output) == "{}\n" {
		if err := os.Remove(configPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("removing config: %w", err)
		}
		cleanupEmptyDir(filepath.Dir(configPath))
		return nil
	}
	return writeConfigFile(configPath, string(output))
}
