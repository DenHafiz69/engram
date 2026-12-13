# Engram

Lightweight, local-first, low-token universal memory MCP server written in Go using SQLite FTS5 (`modernc.org/sqlite`) and the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`).

## Features

- **Single Static Binary**: Pure-Go build with zero CGO or runtime dependencies—fast cold starts and minimal memory overhead.
- **Full-Text Search (SQLite FTS5)**: BM25-ranked search across summaries, tags, and projects with automatic query sanitization and trigger-synced indexing.
- **Safe Multi-Agent Concurrency**: SQLite WAL mode, `busy_timeout`, and immediate write transactions let Antigravity, Claude Desktop, Cursor, Cline, and CLI agents share one memory store concurrently.
- **Low-Token by Design**: Reads static `persona.md` and `workflow.md` directly from disk (zero DB overhead), enforces telegraphic (< 30 word) summaries, and returns compact pipe-delimited results.
- **Deduplication & Atomic Superseding**: Automatically deduplicates active summaries per project and supports `supersedes` to archive and link replaced decisions in one transaction.
- **Recent Context Discovery**: `list_recent` lets agents orient themselves on a project without guessing search keywords.
- **Zero-Go Installer & Smart Updates**: One-line `curl` installer with SHA-256 verification for prebuilt `linux`/`darwin`/`windows` (`amd64`/`arm64`) binaries, up-to-date detection, and automatic source-build fallback.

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
- `-init`: Initialize or migrate `engram.db` and exit without starting the stdio server.
- `-version`: Print the binary version and exit.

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
- Call `get_core_context()` at session start only in harnesses that do not already load your global rules.
- Always pass `project` (active repo name) to `search_memory`, `list_recent`, and `save_memory`; use `general` only for cross-repo or system-wide facts.
- Call `search_memory()` or `list_recent()` before asking about past decisions, with `limit <= 5` and at most 2 targeted queries per task.
- Call `save_memory()` (< 30 words, telegraphic) only for durable facts not obvious from code or `git log` (preferences, external config, rejected options); skip routine commits and trivial fixes.
- Use 2–4 lowercase kebab-case tags as a comma-separated string, pass `supersedes` to replace outdated entries in one call, and use `update_memory_status(id, "archived")` only when archiving with no replacement.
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
