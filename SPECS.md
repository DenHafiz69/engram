# Project Specification: Engram (Universal Local AI Memory for Antigravity & Other Agents)

## 1. Objective
Build `Engram`, a lightweight, local-first, low-token universal memory MCP server using Go, SQLite (with FTS5 via pure-Go `modernc.org/sqlite`), and the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`). Compiled to a single static binary for fast cold-start latency and minimal memory overhead, it must allow Google Antigravity and other local AI agents (Claude Desktop, Cursor, Cline, CLI agents) to share identity, workflow rules, and episodic task memories concurrently without token bloat.

## 2. Directory Structure
Create the project at `~/.engram/` (expand `~` to the full absolute path for all configs):
```text
~/.engram/
├── core/
│   ├── persona.md       # Static identity, tone, communication preferences (< 150 tokens)
│   └── workflow.md      # Coding standards, stack preferences, operational rules (< 200 tokens)
├── engram.db            # SQLite database (WAL mode enabled)
├── engram               # Compiled Go binary (single static executable)
├── main.go              # MCP server entrypoint (stdio transport)
├── db.go                # SQLite + FTS5 schema initialization & queries
├── engram_test.go       # Go tests for FTS5 search, trigger sync & WAL concurrency
├── go.mod               # Dependencies: modelcontextprotocol/go-sdk, modernc.org/sqlite
├── go.sum
└── README.md            # Setup notes & config snippets for other agents

```

## 3. Database Schema (`engram.db`)

Initialize SQLite with `PRAGMA journal_mode=WAL;`, `PRAGMA synchronous=NORMAL;`, and `PRAGMA busy_timeout=5000;` (e.g., via DSN `_pragma` parameters in `modernc.org/sqlite`) to support concurrent multi-agent reads/writes safely.

```sql
CREATE TABLE IF NOT EXISTS memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    category TEXT NOT NULL CHECK(category IN ('job', 'decision', 'preference', 'bug_fix', 'fact')),
    project TEXT DEFAULT 'general',
    summary TEXT NOT NULL,
    tags TEXT,
    status TEXT DEFAULT 'active' CHECK(status IN ('active', 'archived')),
    superseded_by INTEGER,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE VIRTUAL TABLE IF NOT EXISTS memories_fts USING fts5(
    summary,
    tags,
    project,
    content='memories',
    content_rowid='id'
);

CREATE TRIGGER IF NOT EXISTS memories_ai AFTER INSERT ON memories BEGIN
    INSERT INTO memories_fts(rowid, summary, tags, project)
    VALUES (new.id, new.summary, new.tags, new.project);
END;

CREATE TRIGGER IF NOT EXISTS memories_ad AFTER DELETE ON memories BEGIN
    INSERT INTO memories_fts(memories_fts, rowid, summary, tags, project)
    VALUES ('delete', old.id, old.summary, old.tags, old.project);
END;

CREATE TRIGGER IF NOT EXISTS memories_au AFTER UPDATE ON memories BEGIN
    INSERT INTO memories_fts(memories_fts, rowid, summary, tags, project)
    VALUES ('delete', old.id, old.summary, old.tags, old.project);
    INSERT INTO memories_fts(rowid, summary, tags, project)
    VALUES (new.id, new.summary, new.tags, new.project);
END;

```

## 4. MCP Server (`main.go`)

Use the official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) over `stdio` transport (`&mcp.StdioTransport{}`). Keep all tool descriptions and outputs minimal to save tokens.

### Required Tools:

1. `get_core_context() -> string`
* Reads and returns `~/.engram/core/persona.md` and `~/.engram/core/workflow.md`.
* Zero database overhead.


2. `search_memory(query: string, project?: string, include_archived?: bool = false, limit?: int = 5) -> string`
* Queries `memories_fts` with `MATCH` (sanitize special characters so FTS5 never throws syntax errors).
* Filters by `project` (if provided) and `status = 'active'` (unless `include_archived` is `true`).
* Return format (pipe-delimited for minimal tokens):
`[ID] (Project | Category | Date): Summary [Tags]`


3. `list_recent(project?: string, include_archived?: bool = false, limit?: int = 5) -> string`
* Lists the most recently updated memories in the same pipe-delimited format as `search_memory`.


4. `save_memory(category: string, summary: string, project?: string = "general", tags?: string = "", supersedes?: int64) -> string`
* Tool description must instruct the calling agent: "`summary` MUST be a telegraphic, high-density fact under 30 words. No conversational filler."
* Deduplicates active summaries per project (case/whitespace-normalized), returning `Already saved as #<id>` if already present.
* If `supersedes` is provided, atomically archives the old memory, records `superseded_by`, and returns `Saved #<id> (superseded #<old_id>)`.
* Otherwise inserts into `memories` and returns `Saved #<id>`.


5. `update_memory_status(memory_id: int64, status: string) -> string`
* Updates `status` (`active` or `archived`) and `updated_at`.



### MCP Resource:

* Expose `engram://core` mapped to `get_core_context()`.

## 5. Starter Core Files

Create concise, bullet-only templates:

* `~/.engram/core/persona.md`: Communication style, tone, and decision-making preferences.
* `~/.engram/core/workflow.md`: Preferred tech stack, code quality rules, and low-token constraints.

## 6. Antigravity Integration & Deliverables

1. Initialize the Go module (`go mod init engram`), install dependencies (`github.com/modelcontextprotocol/go-sdk/mcp` and `modernc.org/sqlite`), and build the binary (`go build -o engram .`).
2. Initialize `engram.db` and run `go test -v ./...` (`engram_test.go`) to verify FTS5 search, trigger sync, and WAL concurrency.
3. Generate the exact JSON entry for Antigravity's global MCP config (`~/.gemini/config/mcp_config.json`) using **full absolute paths** (do not use `~` or `${workspaceFolder}` in the JSON):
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


4. Draft a short snippet I can add to `~/.gemini/GEMINI.md` (Antigravity global rules) instructing the agent to:
* Call `get_core_context()` at session start only in harnesses that do not already load global rules.
* Always pass `project` (active repo name) to `search_memory`, `list_recent`, and `save_memory` (`general` only for cross-repo or system-wide facts).
* Query `search_memory()` or `list_recent()` with `limit <= 5` and at most 2 targeted queries per task before asking about past decisions.
* Call `save_memory()` (< 30 words, telegraphic) only for durable facts not obvious from code or `git log` (skip routine commits and trivial fixes), with 2–4 lowercase kebab-case tags.
* Prefer `save_memory(..., supersedes=old_id)` over separate `update_memory_status(id, "archived")` calls when replacing outdated facts.

