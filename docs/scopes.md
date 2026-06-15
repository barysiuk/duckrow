# Local and Global Scopes

Duckrow can manage assets in two scopes: project-local and user-global.

## Project-Local Scope

Project-local scope is the default. Commands use the current directory unless
`--dir` is provided.

```bash
duckrow skill install go-review
duckrow mcp install nexus --dir /path/to/project
duckrow agent sync
```

Project-local commands write state to:

```text
<project>/duckrow.lock.json
```

They install into project files such as `.agents/skills/`, `.cursor/mcp.json`,
`.claude/agents/`, and similar project-relative system paths.

## Global Scope

Global scope is explicit. Pass `--global` to manage user-level system locations
instead of the current project.

```bash
duckrow skill install go-review --global
duckrow mcp install nexus --global
duckrow agent sync --global
```

Global commands do not use the current working directory as a project and do not
create or update `./duckrow.lock.json`. They write state to:

```text
~/.duckrow/global.lock.json
```

The global state file uses the same lock schema as project lock files and records
the systems targeted by each global install. `list`, `sync`, and `uninstall` use
that state.

Global scope is currently supported for `install`, `list`, `sync`, and
`uninstall`. Source update commands (`outdated` and `update`) remain
project-local.

## Systems

The `--systems` flag works in both scopes.

```bash
duckrow mcp install nexus --global --systems opencode,claude-code
```

When `--systems` is provided, Duckrow targets exactly those compatible systems.
Incompatible systems are ignored for that asset kind; if none are compatible, the
command fails.

When `--systems` is omitted in global scope, Duckrow targets detected globally
installed systems that support the asset kind. It does not fall back to all known
systems. If no compatible systems are detected, the command fails with a message
that suggests using `--systems`.

Use `duckrow systems list --global --kind mcp --json` to inspect which globally
detected systems Duckrow can target for an asset kind. Unlike install/sync, this
discovery command exits successfully with an empty `systems` array when nothing
is detected.

This differs intentionally from some project-local behavior, where writes are
limited to a project directory and broader fallbacks are safer.

## Scope Validation

`--global` and `--dir` are mutually exclusive.

Invalid:

```bash
duckrow mcp install nexus --global --dir /tmp/project
```

## Global Locations

Duckrow uses system-specific user-level locations in global scope.

| System | Skills | MCP Config | Agents |
|--------|--------|------------|--------|
| OpenCode | `$XDG_CONFIG_HOME/opencode/skills` | `$XDG_CONFIG_HOME/opencode/opencode.json` or `.jsonc` | `$XDG_CONFIG_HOME/opencode/agents` |
| Claude Code | `~/.claude/skills` | `~/.claude/.mcp.json` | `~/.claude/agents` |
| Cursor | `~/.cursor/skills` | `~/.cursor/mcp.json` | - |
| GitHub Copilot CLI | `$COPILOT_HOME/skills` or `~/.copilot/skills` | `$COPILOT_HOME/mcp-config.json` or `~/.copilot/mcp-config.json` | `$COPILOT_HOME/agents` or `~/.copilot/agents` |
| Codex CLI | `$CODEX_HOME/skills` or `~/.codex/skills` | `$CODEX_HOME/config.toml` or `~/.codex/config.toml` | - |
| Gemini CLI | `~/.gemini/skills` | `~/.gemini/settings.json` | `~/.gemini/agents` |

## MCP Runtime Env

For stdio MCP servers, Duckrow writes a runtime wrapper into system config files.

Project-local MCPs use:

```bash
duckrow env --mcp <name> -- <command>
```

Global MCPs use:

```bash
duckrow env --global --mcp <name> -- <command>
```

That lets the runtime helper read `~/.duckrow/global.lock.json` instead of a
project lock file.
