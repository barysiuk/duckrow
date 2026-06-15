package system

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/barysiuk/duckrow/internal/core/asset"
)

// Install overrides BaseSystem to write Codex MCP servers into config.toml.
func (c *Codex) Install(a asset.Asset, projectDir string, opts InstallOptions) error {
	if a.Kind == asset.KindMCP {
		return c.installMCPCodex(a, projectDir, opts)
	}
	return c.BaseSystem.Install(a, projectDir, opts)
}

func (c *Codex) Remove(kind asset.Kind, name string, projectDir string) error {
	if kind == asset.KindMCP {
		return c.removeMCPCodex(name, projectDir)
	}
	return c.BaseSystem.Remove(kind, name, projectDir)
}

func (c *Codex) installMCPCodex(a asset.Asset, projectDir string, opts InstallOptions) error {
	if opts.Global && !c.HasGlobalMCPConfigPath() {
		return fmt.Errorf("system %s does not support global MCP configuration", c.displayName)
	}
	meta, ok := a.Meta.(asset.MCPMeta)
	if !ok {
		return fmt.Errorf("expected MCPMeta, got %T", a.Meta)
	}
	configPath := c.resolveMCPConfigPath(projectDir, opts.Global)
	content, err := readConfigFile(configPath)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	if tomlHasTable(content, "mcp_servers", a.Name) && !opts.Force {
		return ErrAlreadyExists
	}
	content = removeTOMLTable(content, "mcp_servers", a.Name)
	content = strings.TrimRight(content, "\n")
	if content != "" {
		content += "\n\n"
	}
	content += codexMCPTable(a.Name, meta, opts.Global)
	return writeConfigFile(configPath, content)
}

func (c *Codex) removeMCPCodex(name string, projectDir string) error {
	if projectDir == "" && !c.HasGlobalMCPConfigPath() {
		return nil
	}
	configPath := c.resolveMCPConfigPath(projectDir, projectDir == "")
	content, err := readConfigFile(configPath)
	if err != nil {
		return fmt.Errorf("reading config: %w", err)
	}
	if content == "" {
		return nil
	}
	updated := removeTOMLTable(content, "mcp_servers", name)
	if updated == content {
		return nil
	}
	if strings.TrimSpace(updated) == "" {
		if err := os.Remove(configPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("removing config: %w", err)
		}
		cleanupEmptyDir(filepath.Dir(configPath))
		return nil
	}
	return writeConfigFile(configPath, strings.TrimRight(updated, "\n")+"\n")
}

func codexMCPTable(name string, meta asset.MCPMeta, global bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[mcp_servers.%s]\n", tomlKey(name))
	if meta.IsStdio() {
		args := []string{"env", "--mcp", name, "--"}
		if global {
			args = []string{"env", "--global", "--mcp", name, "--"}
		}
		args = append(args, meta.Command)
		args = append(args, meta.Args...)
		fmt.Fprintf(&b, "command = %q\n", "duckrow")
		fmt.Fprintf(&b, "args = %s\n", tomlStringArray(args))
	} else {
		fmt.Fprintf(&b, "url = %q\n", meta.URL)
	}
	return b.String()
}

func tomlHasTable(content string, prefix string, name string) bool {
	needle := "[" + prefix + "." + tomlKey(name) + "]"
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == needle {
			return true
		}
	}
	return false
}

func removeTOMLTable(content string, prefix string, name string) string {
	target := "[" + prefix + "." + tomlKey(name) + "]"
	lines := strings.Split(content, "\n")
	var out []string
	skipping := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == target {
				skipping = true
				continue
			}
			skipping = false
		}
		if !skipping {
			out = append(out, line)
		}
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

func tomlKey(key string) string {
	if key == "" {
		return "\"\""
	}
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return fmt.Sprintf("%q", key)
	}
	return key
}

func tomlStringArray(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
