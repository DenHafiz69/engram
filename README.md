# Engram

Lightweight, local-first, low-token universal memory MCP server written in Go using SQLite FTS5 (`modernc.org/sqlite`) and the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`).

## Quick Install & Update

Downloads the prebuilt static binary (with SHA-256 verification) — **no Go toolchain required**. Re-running the same command checks if Engram is already installed and updates only when a newer binary is available (while preserving your `core/` files and database). Falls back to building from source if no release binary matches your platform:

```bash
curl -fsSL https://raw.githubusercontent.com/DenHafiz69/engram/main/install.sh | bash
```

Optional environment overrides:
- `ENGRAM_HOME`: Target directory (default `~/.engram`)
- `ENGRAM_VERSION`: Release tag to install (default `latest`, e.g. `v0.1.0`)
- `ENGRAM_FROM_SOURCE=1`: Force building from source (`ENGRAM_REF` defaults to `main`)

### Creating a Release

Push a version tag to trigger `.github/workflows/release.yml`, which tests and publishes static binaries (`linux`/`darwin`/`windows`, `amd64`/`arm64`) plus `checksums.txt`:

```bash
git tag v0.1.0 && git push origin v0.1.0
```

## Build & Install (Manual)

```bash
go test -v -race ./...
go build -o ~/.engram/engram .
mkdir -p ~/.engram/core
cp -n core/persona.md core/workflow.md ~/.engram/core/
~/.engram/engram -init
```

### Runtime Flags & Environment

- `-dir <path>`: Override data directory (default: `~/.engram`, or `$ENGRAM_HOME` if set).
- `-init`: Initialize `engram.db` and exit without starting the stdio server.

## MCP Tools & Resource

- `get_core_context()`: Reads `~/.engram/core/persona.md` and `~/.engram/core/workflow.md` (zero DB overhead).
- `search_memory(query, project?, include_archived?, limit?)`: FTS5 full-text search returning pipe-delimited rows: `[ID] (Project | Category | Date): Summary [Tags]`.
- `list_recent(project?, include_archived?, limit?)`: Lists the most recently updated memories in the same pipe-delimited format.
- `save_memory(category, summary, project?, tags?, supersedes?)`: Persists a telegraphic (< 30 words) memory under `job`, `decision`, `preference`, `bug_fix`, or `fact`. Deduplicates active summaries per project; passing `supersedes` atomically archives and links the replaced memory ID.
- `update_memory_status(memory_id, status)`: Sets status to `active` or `archived`.
- Resource `engram://core`: Exposes the same core context as `get_core_context()`.

## Antigravity Setup

Add to `~/.gemini/config/mcp_config.json` (use full absolute paths):

```json
{
  "mcpServers": {
    "engram": {
      "command": "/ABSOLUTE/PATH/TO/.engram/engram",
      "args": []
    }
  }
}
```

Add to `~/.gemini/GEMINI.md`:

```markdown
## Engram Memory Rules
- Call `get_core_context()` at the start of new sessions.
- Call `search_memory()` before asking about past project decisions.
- Call `save_memory()` with a compressed (< 30 words) summary whenever a major job, bug fix, or architectural decision is completed.
```

## Other Agents (Claude Desktop / Cursor / Cline)

Point any MCP-compatible client at the same compiled binary over `stdio`:

```json
{
  "mcpServers": {
    "engram": {
      "command": "/ABSOLUTE/PATH/TO/.engram/engram",
      "args": []
    }
  }
}
```

## License

Licensed under the [GNU General Public License v3.0](LICENSE).
