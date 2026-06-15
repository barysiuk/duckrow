# JSON Output Reference

duckrow supports `--json` on user-facing, non-interactive CLI commands. The
root `duckrow` command launches the TUI and does not support JSON. The internal
`duckrow env` runtime helper is also excluded.

JSON output uses explicit CLI response types with lower-case field names. The
schemas intentionally include only fields useful for automation; internal Go
structs and parser metadata are not exposed.

## Common Rules

- Successful result objects include `"ok": true`.
- Commands that naturally list resources return arrays.
- Empty lists return `[]`.
- Human-readable output remains the default when `--json` is not passed.
- Errors still use the normal CLI error path and are written to stderr.
- New fields may be added in future releases, but existing documented fields are
  treated as the scripting contract.

The integration test `json_fixtures.txtar` compares representative JSON stdout
against saved fixtures. If a documented schema changes intentionally, update the
fixture in the same change.

## Resource Shapes

Asset object:

```json
{
  "kind": "skill",
  "name": "code-review",
  "description": "Review code changes",
  "author": "acme",
  "path": "/path/to/project/.agents/skills/code-review",
  "source": "github.com/acme/skills/code-review",
  "commit": "a1b2c3d4...",
  "ref": "main",
  "systems": ["opencode"],
  "registry": "my-org",
  "configHash": "sha256:abc123...",
  "requiredEnv": ["DB_URL"]
}
```

Fields are omitted when they do not apply.

Asset fields:

| Field | Type | Description |
|-------|------|-------------|
| `kind` | string | Asset kind: `skill`, `mcp`, or `agent`. |
| `name` | string | Asset name. |
| `description` | string | Short description when known. |
| `author` | string | Skill author when known. |
| `path` | string | Installed file or directory path when relevant. |
| `source` | string | Source recorded in the lock file or install result. |
| `commit` | string | Git commit for source-based assets. |
| `ref` | string | Git ref when present. |
| `systems` | array of strings | Systems that received or contain the asset. |
| `registry` | string | Registry name for registry-backed assets. |
| `configHash` | string | MCP configuration hash from the lock file. |
| `requiredEnv` | array of strings | Environment variables required by an MCP. |

Result object:

```json
{
  "ok": true,
  "action": "install",
  "kind": "skill",
  "targetDir": "/path/to/project",
  "global": false,
  "lockUpdated": true,
  "counts": {
    "installed": 1,
    "skipped": 0,
    "errors": 0
  },
  "assets": []
}
```

Result fields:

| Field | Type | Description |
|-------|------|-------------|
| `ok` | boolean | `true` for successful command output. For JSON error summaries, `false` can be returned before the command exits non-zero. |
| `action` | string | Operation name, such as `install`, `uninstall`, `sync`, `update`, or `registry.add`. |
| `kind` | string | Asset kind when the operation targets one kind. |
| `targetDir` | string | Target project directory when applicable. |
| `global` | boolean | Present and true when a command used global scope. |
| `dryRun` | boolean | Present and true for dry-run operations. |
| `lockUpdated` | boolean | Whether the command updated `duckrow.lock.json`. |
| `counts` | object | Summary counts for mutating operations. |
| `assets` | array | Assets affected by the operation. |
| `kinds` | array | Per-kind summary for top-level `sync`. |
| `systems` | array | Per-system install/remove details for commands that target systems. |
| `folders` | array | Bookmark folders affected by bookmark commands. |
| `registries` | array | Registries affected by registry commands. |
| `requiredEnv` | object | Map of env var name to MCP names that require it. |
| `status` | object | Reserved for commands that wrap status output. |
| `version` | object | Version payload for `duckrow version --json`. |

Detected system object:

```json
{
  "name": "opencode",
  "displayName": "OpenCode",
  "detected": true,
  "active": true,
  "targetable": true,
  "supportedKinds": ["skill", "mcp", "agent"],
  "signals": ["/path/to/project/opencode.json"],
  "paths": {
    "skills": "/path/to/project/.agents/skills",
    "mcpConfig": "opencode.json",
    "agents": "/path/to/project/.opencode/agents"
  }
}
```

Detected system fields:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Machine-readable system name for `--systems`. |
| `displayName` | string | Human-readable system name. |
| `detected` | boolean | Always true for returned systems. Undetected systems are omitted. |
| `active` | boolean | Project scope only; true when folder config signals are present. |
| `targetable` | boolean | Whether the system can be targeted for the requested scope and kind. |
| `supportedKinds` | array of strings | Asset kinds supported by the system. |
| `signals` | array of strings | Config or global paths Duckrow uses for detection. |
| `paths` | object | Relevant target paths for the requested scope/kind. |

Counts fields:

| Field | Type | Description |
|-------|------|-------------|
| `installed` | integer | Number of installed assets or system entries. |
| `updated` | integer | Number of updated assets. |
| `removed` | integer | Number of removed assets. |
| `skipped` | integer | Number of skipped assets or system entries. |
| `errors` | integer | Number of non-fatal per-item errors before command exit. |

## Version

```bash
duckrow version --json
```

```json
{
  "ok": true,
  "action": "version",
  "version": {
    "version": "dev",
    "commit": "unknown",
    "date": "unknown"
  }
}
```

## Bookmarks

```bash
duckrow bookmark list --json
```

Returns an array:

```json
[
  { "path": "/path/to/project" }
]
```

`bookmark add --json` and `bookmark remove --json` return result objects with a
`folders` array.

Folder fields:

| Field | Type | Description |
|-------|------|-------------|
| `path` | string | Absolute folder path. |

## Status

```bash
duckrow status --json
```

```json
{
  "folder": "/path/to/project",
  "tracked": true,
  "systems": ["OpenCode"],
  "assets": {
    "skill": [],
    "mcp": [],
    "agent": []
  }
}
```

`assets` is keyed by asset kind. Missing or empty kinds may be omitted.

Status fields:

| Field | Type | Description |
|-------|------|-------------|
| `folder` | string | Absolute folder path inspected by the command. |
| `tracked` | boolean | Whether the folder is bookmarked. |
| `systems` | array of strings | Active systems detected in the folder. Omitted when none are active. |
| `assets` | object | Map from asset kind to arrays of asset objects. |

## Systems

```bash
duckrow systems list --json
duckrow systems list --global --kind mcp --json
```

```json
{
  "ok": true,
  "action": "systems.list",
  "kind": "mcp",
  "global": true,
  "systems": [
    {
      "name": "opencode",
      "displayName": "OpenCode",
      "detected": true,
      "targetable": true,
      "supportedKinds": ["skill", "mcp", "agent"],
      "signals": ["/Users/me/.config/opencode"],
      "paths": {
        "mcpConfig": "/Users/me/.config/opencode/opencode.json"
      }
    }
  ]
}
```

`systems` contains detected systems only. If no systems are detected for the requested scope and kind, `systems` is an empty array and the command still exits successfully.

## Asset Lists

```bash
duckrow skill list --json
duckrow mcp list --json
duckrow mcp list --global --json
duckrow agent list --json
```

All list commands return arrays of asset objects.

Skill list example:

```json
[
  {
    "kind": "skill",
    "name": "code-review",
    "description": "Review code changes",
    "author": "acme",
    "path": "/path/to/project/.agents/skills/code-review"
  }
]
```

MCP list example:

```json
[
  {
    "kind": "mcp",
    "name": "internal-db",
    "registry": "my-org",
    "configHash": "sha256:abc123...",
    "requiredEnv": ["DB_URL"]
  }
]
```

Global MCP list example:

```json
[
  {
    "kind": "mcp",
    "name": "nexus",
    "registry": "global-mcps",
    "systems": ["opencode"],
    "configHash": "sha256:abc123...",
    "requiredEnv": ["NEXUS_TOKEN"]
  }
]
```

Agent list example:

```json
[
  {
    "kind": "agent",
    "name": "deploy-specialist",
    "description": "Deployment automation agent",
    "systems": ["Claude Code", "OpenCode"]
  }
]
```

## Install, Uninstall, Sync, Update

```bash
duckrow skill install <source-or-name> --json
duckrow skill uninstall <name> --json
duckrow skill sync --json
duckrow skill update <name> --json
```

The same shape is available for `agent` commands. MCP supports `install`,
`uninstall`, `list`, and `sync`; MCP does not support `outdated` or `update`.

Mutating commands return result objects with `action`, `kind`, `targetDir`,
`counts`, and relevant `assets`. Commands that write or remove lock entries also
include `lockUpdated` when applicable.

## Outdated

```bash
duckrow skill outdated --json
duckrow agent outdated --json
```

Returns an array:

```json
[
  {
    "name": "code-review",
    "source": "github.com/acme/skills/code-review",
    "installed": "a1b2c3d4...",
    "available": "b2c3d4e5...",
    "hasUpdate": true
  }
]
```

Outdated fields:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Asset name. |
| `source` | string | Source recorded in the lock file. |
| `installed` | string | Commit currently pinned in the lock file. |
| `available` | string | Latest available commit resolved from the source or registry cache. |
| `hasUpdate` | boolean | Whether `available` differs from `installed`. |

## Top-Level Sync

```bash
duckrow sync --json
```

Returns one result object aggregating all asset kinds.

```json
{
  "ok": true,
  "action": "sync",
  "targetDir": "/path/to/project",
  "counts": {
    "installed": 1,
    "skipped": 2
  },
  "kinds": [
    {
      "kind": "skill",
      "counts": {
        "installed": 1
      }
    }
  ]
}
```

## Registries

```bash
duckrow registry list --json
duckrow registry add <repo-url> --json
duckrow registry refresh [name-or-repo] --json
duckrow registry remove <name-or-repo> --json
```

`registry list --json` and `registry refresh --json` without an argument return
arrays of registry objects:

```json
[
  {
    "name": "my-org",
    "repo": "https://github.com/acme/duckrow-registry.git",
    "description": "Team assets",
    "assets": {
      "skills": 3,
      "mcps": 2,
      "agents": 1
    },
    "status": "ok"
  }
]
```

`registry add`, `registry refresh <name>`, and `registry remove` return result
objects with a `registries` array.

Adding the exact same registry URL again exits successfully and returns registry
status `updated` instead of adding a duplicate config entry.

Registry fields:

| Field | Type | Description |
|-------|------|-------------|
| `name` | string | Registry manifest name. |
| `repo` | string | Registry repository URL or path from config. |
| `description` | string | Registry description from the manifest. |
| `assets` | object | Asset counts by kind. |
| `status` | string | Operation status such as `ok`, `added`, `updated`, `refreshed`, `removed`, or `error`. |
| `error` | string | Error text when `status` is `error`. |

Registry asset count fields:

| Field | Type | Description |
|-------|------|-------------|
| `skills` | integer | Number of skill entries in the registry. |
| `mcps` | integer | Number of MCP entries in the registry. |
| `agents` | integer | Number of agent entries in the registry. |
