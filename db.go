package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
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
`

var validCategories = map[string]bool{
	"job":        true,
	"decision":   true,
	"preference": true,
	"bug_fix":    true,
	"fact":       true,
}

var validStatuses = map[string]bool{
	"active":   true,
	"archived": true,
}

// Store manages the Engram SQLite database and core markdown files.
type Store struct {
	baseDir string
	db      *sql.DB
}

// OpenStore initializes the Engram directory and SQLite database in WAL mode.
func OpenStore(baseDir string) (*Store, error) {
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return nil, fmt.Errorf("create base dir: %w", err)
	}

	dbPath := filepath.Join(baseDir, "engram.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_txlock=immediate", dbPath)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Allow concurrent readers while SQLite serializes writers via busy_timeout.
	db.SetMaxOpenConns(4)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure pragmas: %w", err)
	}

	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}

	if err := migrateSchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	return &Store{
		baseDir: baseDir,
		db:      db,
	}, nil
}

// migrateSchema applies backward-compatible schema additions to existing databases.
func migrateSchema(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(memories);`)
	if err != nil {
		return fmt.Errorf("inspect memories table: %w", err)
	}
	defer rows.Close()

	hasSupersededBy := false
	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return fmt.Errorf("scan table_info: %w", err)
		}
		if name == "superseded_by" {
			hasSupersededBy = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate table_info: %w", err)
	}

	if !hasSupersededBy {
		if _, err := db.Exec(`ALTER TABLE memories ADD COLUMN superseded_by INTEGER;`); err != nil {
			return fmt.Errorf("add superseded_by column: %w", err)
		}
	}
	return nil
}

// Close closes the underlying SQLite connection pool.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// GetCoreContext reads persona.md and workflow.md directly from disk with zero DB overhead.
func (s *Store) GetCoreContext() (string, error) {
	coreDir := filepath.Join(s.baseDir, "core")
	files := []struct {
		title string
		name  string
	}{
		{title: "Persona", name: "persona.md"},
		{title: "Workflow", name: "workflow.md"},
	}

	var parts []string
	for _, f := range files {
		p := filepath.Join(coreDir, f.name)
		data, err := os.ReadFile(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				parts = append(parts, fmt.Sprintf("# %s\n(missing: %s)", f.title, p))
				continue
			}
			return "", fmt.Errorf("read %s: %w", f.name, err)
		}
		content := strings.TrimSpace(string(data))
		if content != "" {
			parts = append(parts, content)
		}
	}

	if len(parts) == 0 {
		return "(no core context configured)", nil
	}
	return strings.Join(parts, "\n\n---\n\n"), nil
}

// SanitizeFTS5Query converts arbitrary user input into a safe FTS5 MATCH expression
// so special characters and FTS5 operators never cause syntax errors.
func SanitizeFTS5Query(raw string) string {
	fields := strings.Fields(raw)
	tokens := make([]string, 0, len(fields))

	for _, field := range fields {
		// Split on punctuation that doesn't belong inside words while preserving
		// alphanumeric tokens so FTS5 never receives empty or malformed phrases.
		sub := strings.FieldsFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
		})
		for _, tok := range sub {
			if tok == "" {
				continue
			}
			escaped := strings.ReplaceAll(tok, `"`, `""`)
			tokens = append(tokens, `"`+escaped+`"`)
		}
	}

	return strings.Join(tokens, " ")
}

func formatMemoryLine(id int64, proj, category, date, summary, tags string) string {
	tags = strings.TrimSpace(tags)
	if tags != "" {
		return fmt.Sprintf("[%d] (%s | %s | %s): %s [%s]", id, proj, category, date, summary, tags)
	}
	return fmt.Sprintf("[%d] (%s | %s | %s): %s", id, proj, category, date, summary)
}

func normalizeSummary(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// SaveResult describes the outcome of SaveMemory.
type SaveResult struct {
	ID           int64
	Deduplicated bool
	SupersededID int64
}

// SearchMemory queries memories_fts and returns pipe-delimited results for minimal tokens.
func (s *Store) SearchMemory(ctx context.Context, query string, project string, includeArchived bool, limit int) (string, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 50 {
		limit = 50
	}

	ftsQuery := SanitizeFTS5Query(query)
	if ftsQuery == "" {
		return "No matching memories.", nil
	}

	var (
		sb   strings.Builder
		args []any
	)

	sb.WriteString(`
SELECT m.id, m.project, m.category, substr(m.created_at, 1, 10), m.summary, COALESCE(m.tags, '')
FROM memories_fts f
JOIN memories m ON m.id = f.rowid
WHERE memories_fts MATCH ?`)
	args = append(args, ftsQuery)

	if strings.TrimSpace(project) != "" {
		sb.WriteString(` AND m.project = ?`)
		args = append(args, strings.TrimSpace(project))
	}

	if !includeArchived {
		sb.WriteString(` AND m.status = 'active'`)
	}

	sb.WriteString(` ORDER BY bm25(memories_fts), m.id DESC LIMIT ?`)
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return "", fmt.Errorf("search memories: %w", err)
	}
	defer rows.Close()

	var lines []string
	for rows.Next() {
		var (
			id       int64
			proj     string
			category string
			date     string
			summary  string
			tags     string
		)
		if err := rows.Scan(&id, &proj, &category, &date, &summary, &tags); err != nil {
			return "", fmt.Errorf("scan memory: %w", err)
		}
		lines = append(lines, formatMemoryLine(id, proj, category, date, summary, tags))
	}

	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterate memories: %w", err)
	}

	if len(lines) == 0 {
		return "No matching memories.", nil
	}
	return strings.Join(lines, "\n"), nil
}

// ListRecent returns the most recently updated memories in pipe-delimited format.
func (s *Store) ListRecent(ctx context.Context, project string, includeArchived bool, limit int) (string, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 50 {
		limit = 50
	}

	var (
		sb   strings.Builder
		args []any
	)

	sb.WriteString(`
SELECT id, project, category, substr(created_at, 1, 10), summary, COALESCE(tags, '')
FROM memories
WHERE 1=1`)

	if strings.TrimSpace(project) != "" {
		sb.WriteString(` AND project = ?`)
		args = append(args, strings.TrimSpace(project))
	}

	if !includeArchived {
		sb.WriteString(` AND status = 'active'`)
	}

	sb.WriteString(` ORDER BY updated_at DESC, id DESC LIMIT ?`)
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return "", fmt.Errorf("list recent memories: %w", err)
	}
	defer rows.Close()

	var lines []string
	for rows.Next() {
		var (
			id       int64
			proj     string
			category string
			date     string
			summary  string
			tags     string
		)
		if err := rows.Scan(&id, &proj, &category, &date, &summary, &tags); err != nil {
			return "", fmt.Errorf("scan memory: %w", err)
		}
		lines = append(lines, formatMemoryLine(id, proj, category, date, summary, tags))
	}

	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterate memories: %w", err)
	}

	if len(lines) == 0 {
		return "No memories found.", nil
	}
	return strings.Join(lines, "\n"), nil
}

// SaveMemory inserts a new memory record with deduplication and optional superseding.
func (s *Store) SaveMemory(ctx context.Context, category, summary, project, tags string, supersedes int64) (SaveResult, error) {
	category = strings.TrimSpace(category)
	if !validCategories[category] {
		return SaveResult{}, fmt.Errorf("invalid category %q: must be one of job, decision, preference, bug_fix, fact", category)
	}

	summary = strings.TrimSpace(summary)
	if summary == "" {
		return SaveResult{}, errors.New("summary must not be empty")
	}
	if n := len(strings.Fields(summary)); n >= 30 {
		return SaveResult{}, fmt.Errorf("summary is %d words: must be under 30; move detail to a repo file", n)
	}

	project = strings.TrimSpace(project)
	if project == "" {
		project = "general"
	}

	tags = strings.TrimSpace(tags)
	normSummary := normalizeSummary(summary)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SaveResult{}, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Verify target memory exists if superseding.
	if supersedes > 0 {
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM memories WHERE id = ?`, supersedes).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return SaveResult{}, fmt.Errorf("memory #%d to supersede not found", supersedes)
		}
		if err != nil {
			return SaveResult{}, fmt.Errorf("check superseded memory: %w", err)
		}
	}

	// Deduplicate against active memories in the same project (excluding the row being superseded).
	rows, err := tx.QueryContext(ctx,
		`SELECT id, summary FROM memories WHERE project = ? AND status = 'active'`,
		project,
	)
	if err != nil {
		return SaveResult{}, fmt.Errorf("check duplicates: %w", err)
	}
	var duplicateID int64
	for rows.Next() {
		var (
			existingID      int64
			existingSummary string
		)
		if err := rows.Scan(&existingID, &existingSummary); err != nil {
			_ = rows.Close()
			return SaveResult{}, fmt.Errorf("scan duplicate check: %w", err)
		}
		if existingID == supersedes {
			continue
		}
		if normalizeSummary(existingSummary) == normSummary {
			duplicateID = existingID
			break
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return SaveResult{}, fmt.Errorf("iterate duplicate check: %w", err)
	}
	_ = rows.Close()

	if duplicateID > 0 {
		return SaveResult{ID: duplicateID, Deduplicated: true}, nil
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO memories (category, project, summary, tags) VALUES (?, ?, ?, ?)`,
		category, project, summary, tags,
	)
	if err != nil {
		return SaveResult{}, fmt.Errorf("insert memory: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return SaveResult{}, fmt.Errorf("last insert id: %w", err)
	}

	if supersedes > 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE memories SET status = 'archived', superseded_by = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
			id, supersedes,
		); err != nil {
			return SaveResult{}, fmt.Errorf("archive superseded memory: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return SaveResult{}, fmt.Errorf("commit memory: %w", err)
	}

	return SaveResult{ID: id, SupersededID: supersedes}, nil
}

// UpdateMemoryStatus updates a memory's status ('active' or 'archived') and updated_at timestamp.
func (s *Store) UpdateMemoryStatus(ctx context.Context, memoryID int64, status string) error {
	status = strings.TrimSpace(status)
	if !validStatuses[status] {
		return fmt.Errorf("invalid status %q: must be active or archived", status)
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE memories SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		status, memoryID,
	)
	if err != nil {
		return fmt.Errorf("update memory status: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("memory #%d not found", memoryID)
	}
	return nil
}
