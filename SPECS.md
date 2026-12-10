# Project Specification: Engram (Universal Local AI Memory for Antigravity & Other Agents)

## 1. Objective
Build `Engram`, a lightweight, local-first, low-token universal memory MCP server using Python, SQLite (with FTS5), and `FastMCP`. It must allow Google Antigravity and other local AI agents (Claude Desktop, Cursor, Cline, CLI agents) to share identity, workflow rules, and episodic task memories concurrently without token bloat.

## 2. Directory Structure
Create the project at `~/.engram/` (expand `~` to the full absolute path for all configs):
```text
~/.engram/
├── core/
│   ├── persona.md       # Static identity, tone, communication preferences (< 150 tokens)
│   └── workflow.md      # Coding standards, stack preferences, operational rules (< 200 tokens)
├── engram.db            # SQLite database (WAL mode enabled)
├── server.py            # FastMCP server (stdio transport)
├── pyproject.toml       # Dependencies: mcp[cli]
├── test_engram.py       # Verification script for FTS5 search & concurrency
└── README.md            # Setup notes & config snippets for other agents

```

## 3. Database Schema (`engram.db`)

Initialize SQLite with `PRAGMA journal_mode=WAL;` and `PRAGMA synchronous=NORMAL;` to support concurrent multi-agent reads/writes safely.

```sql
CREATE TABLE IF NOT EXISTS memories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    category TEXT NOT NULL CHECK(category IN ('job', 'decision', 'preference', 'bug_fix', 'fact')),
    project TEXT DEFAULT 'general',
    summary TEXT NOT NULL,
    tags TEXT,
    status TEXT DEFAULT 'active' CHECK(status IN ('active', 'archived')),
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

## 4. MCP Server (`server.py`)

Use Python `mcp` (`FastMCP`) over `stdio` transport. Keep all tool docstrings and outputs minimal to save tokens.

### Required Tools:

1. `get_core_context() -> str`
* Reads and returns `~/.engram/core/persona.md` and `~/.engram/core/workflow.md`.
* Zero database overhead.


2. `search_memory(query: str, project: str | None = None, include_archived: bool = False, limit: int = 5) -> str`
* Queries `memories_fts` with `MATCH` (sanitize special characters so FTS5 never throws syntax errors).
* Filters by `project` (if provided) and `status = 'active'` (unless `include_archived=True`).
* Return format (pipe-delimited for minimal tokens):
`[ID] (Project | Category | Date): Summary [Tags]`


3. `save_memory(category: str, summary: str, project: str = "general", tags: str = "") -> str`
* Docstring must instruct the calling agent: "`summary` MUST be a telegraphic, high-density fact under 30 words. No conversational filler."
* Inserts into `memories` and returns `Saved #<id>`.


4. `update_memory_status(memory_id: int, status: str) -> str`
* Updates `status` (`active` or `archived`) and `updated_at`.



### MCP Resource:

* Expose `engram://core` mapped to `get_core_context()`.

## 5. Starter Core Files

Create concise, bullet-only templates:

* `~/.engram/core/persona.md`: Communication style, tone, and decision-making preferences.
* `~/.engram/core/workflow.md`: Preferred tech stack, code quality rules, and low-token constraints.

## 6. Antigravity Integration & Deliverables

1. Set up the Python environment (`uv` preferred, or standard `venv`) and install `mcp[cli]`.
2. Initialize `engram.db` and run `test_engram.py` to verify FTS5 search, trigger sync, and WAL concurrency.
3. Generate the exact JSON entry for Antigravity's global MCP config (`~/.gemini/config/mcp_config.json`) using **full absolute paths** (do not use `~` or `${workspaceFolder}` in the JSON):
```json
{
  "mcpServers": {
    "engram": {
      "command": "/ABSOLUTE/PATH/TO/PYTHON_OR_UV",
      "args": ["run", "--directory", "/ABSOLUTE/PATH/TO/.engram", "server.py"]
    }
  }
}

```


4. Draft a short snippet I can add to `~/.gemini/GEMINI.md` (Antigravity global rules) instructing the agent to:
* Call `get_core_context()` at the start of new sessions.
* Call `search_memory()` before asking about past project decisions.
* Call `save_memory()` with a compressed (< 30 words) summary whenever a major job, bug fix, or architectural decision is completed.

