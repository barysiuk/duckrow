package system

import "github.com/barysiuk/duckrow/internal/core/asset"

// Codex implements the System interface for the Codex CLI.
type Codex struct {
	BaseSystem
}

// NewCodex creates a configured Codex system.
func NewCodex() *Codex {
	return &Codex{BaseSystem{
		name:                "codex",
		displayName:         "Codex CLI",
		universal:           true,
		skillsDir:           ".agents/skills",
		globalSkillsDir:     "$CODEX_HOME/skills",
		detectPaths:         []string{"$CODEX_HOME"},
		configSignals:       []string{"codex.md", ".codex/config.toml"},
		supportedKinds:      []asset.Kind{asset.KindSkill, asset.KindMCP},
		mcpConfigPath:       ".codex/config.toml",
		globalMCPConfigPath: "$CODEX_HOME/config.toml",
	}}
}

// Codex is universal for skills and uses TOML config for MCP servers.

func init() { Register(NewCodex()) }
