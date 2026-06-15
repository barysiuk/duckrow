package system

import "github.com/barysiuk/duckrow/internal/core/asset"

// GeminiCLI implements the System interface for the Gemini CLI.
type GeminiCLI struct {
	BaseSystem
}

// NewGeminiCLI creates a configured Gemini CLI system.
func NewGeminiCLI() *GeminiCLI {
	return &GeminiCLI{BaseSystem{
		name:                "gemini-cli",
		displayName:         "Gemini CLI",
		universal:           true,
		skillsDir:           ".agents/skills",
		agentsDir:           ".gemini/agents",
		globalSkillsDir:     "~/.gemini/skills",
		globalAgentsDir:     "~/.gemini/agents",
		detectPaths:         []string{"~/.gemini"},
		configSignals:       []string{"GEMINI.md", ".gemini/settings.json"},
		supportedKinds:      []asset.Kind{asset.KindSkill, asset.KindMCP, asset.KindAgent},
		mcpConfigPath:       ".gemini/settings.json",
		globalMCPConfigPath: "~/.gemini/settings.json",
		mcpConfigKey:        "mcpServers",
	}}
}

// Gemini CLI is universal for skills and stores MCP servers in settings.json.

func init() { Register(NewGeminiCLI()) }
