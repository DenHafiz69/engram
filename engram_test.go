package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func setupTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	coreDir := filepath.Join(dir, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatalf("mkdir core: %v", err)
	}
	if err := os.WriteFile(filepath.Join(coreDir, "persona.md"), []byte("# Persona\n- Concise, direct."), 0o644); err != nil {
		t.Fatalf("write persona: %v", err)
	}
	if err := os.WriteFile(filepath.Join(coreDir, "workflow.md"), []byte("# Workflow\n- Prefer Go."), 0o644); err != nil {
		t.Fatalf("write workflow: %v", err)
	}

	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, dir
}

func TestWALModeEnabled(t *testing.T) {
	store, _ := setupTestStore(t)

	var mode string
	if err := store.db.QueryRow(`PRAGMA journal_mode;`).Scan(&mode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if strings.ToLower(mode) != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", mode)
	}
}

func TestGetCoreContext(t *testing.T) {
	store, _ := setupTestStore(t)

	ctxText, err := store.GetCoreContext()
	if err != nil {
		t.Fatalf("GetCoreContext: %v", err)
	}
	if !strings.Contains(ctxText, "Concise, direct.") || !strings.Contains(ctxText, "Prefer Go.") {
		t.Fatalf("unexpected core context:\n%s", ctxText)
	}
}

func TestFTS5SearchAndFilters(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	res1, err := store.SaveMemory(ctx, "decision", "Use Go and modernc sqlite for fast cold start", "engram", "go,sqlite", 0)
	if err != nil {
		t.Fatalf("SaveMemory 1: %v", err)
	}
	id1 := res1.ID
	res2, err := store.SaveMemory(ctx, "bug_fix", "Fixed sqlite busy timeout under concurrent agents", "engram", "sqlite,wal", 0)
	if err != nil {
		t.Fatalf("SaveMemory 2: %v", err)
	}
	id2 := res2.ID
	_, err = store.SaveMemory(ctx, "fact", "Other project uses sqlite too", "other", "sqlite", 0)
	if err != nil {
		t.Fatalf("SaveMemory 3: %v", err)
	}

	// Search scoped to project
	res, err := store.SearchMemory(ctx, "sqlite", "engram", false, 5)
	if err != nil {
		t.Fatalf("SearchMemory: %v", err)
	}
	if !strings.Contains(res, fmt.Sprintf("[%d] (engram | decision |", id1)) {
		t.Fatalf("expected memory #%d in results:\n%s", id1, res)
	}
	if !strings.Contains(res, "[go,sqlite]") {
		t.Fatalf("expected tags in pipe-delimited output:\n%s", res)
	}
	if strings.Contains(res, "(other |") {
		t.Fatalf("unexpected other project in filtered results:\n%s", res)
	}

	// Archive id2 and verify it is excluded by default, included when requested
	if err := store.UpdateMemoryStatus(ctx, id2, "archived"); err != nil {
		t.Fatalf("UpdateMemoryStatus: %v", err)
	}

	activeOnly, err := store.SearchMemory(ctx, "busy timeout", "engram", false, 5)
	if err != nil {
		t.Fatalf("SearchMemory activeOnly: %v", err)
	}
	if activeOnly != "No matching memories." {
		t.Fatalf("expected archived memory to be excluded, got:\n%s", activeOnly)
	}

	withArchived, err := store.SearchMemory(ctx, "busy timeout", "engram", true, 5)
	if err != nil {
		t.Fatalf("SearchMemory withArchived: %v", err)
	}
	if !strings.Contains(withArchived, fmt.Sprintf("[%d]", id2)) {
		t.Fatalf("expected archived memory #%d when include_archived=true, got:\n%s", id2, withArchived)
	}
}

func TestFTS5TriggerSyncUpdateAndDelete(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	saved, err := store.SaveMemory(ctx, "fact", "Initial alpha keyword", "engram", "v1", 0)
	if err != nil {
		t.Fatalf("SaveMemory: %v", err)
	}
	id := saved.ID

	// Update summary directly to verify memories_au trigger syncs FTS5
	if _, err := store.db.ExecContext(ctx, `UPDATE memories SET summary = 'Updated omega keyword' WHERE id = ?`, id); err != nil {
		t.Fatalf("update memory: %v", err)
	}

	oldRes, err := store.SearchMemory(ctx, "alpha", "", true, 5)
	if err != nil {
		t.Fatalf("SearchMemory old term: %v", err)
	}
	if oldRes != "No matching memories." {
		t.Fatalf("expected old term to be removed from FTS5, got:\n%s", oldRes)
	}

	newRes, err := store.SearchMemory(ctx, "omega", "", true, 5)
	if err != nil {
		t.Fatalf("SearchMemory new term: %v", err)
	}
	if !strings.Contains(newRes, fmt.Sprintf("[%d]", id)) {
		t.Fatalf("expected updated term in FTS5, got:\n%s", newRes)
	}

	// Delete row directly to verify memories_ad trigger removes it from FTS5
	if _, err := store.db.ExecContext(ctx, `DELETE FROM memories WHERE id = ?`, id); err != nil {
		t.Fatalf("delete memory: %v", err)
	}

	delRes, err := store.SearchMemory(ctx, "omega", "", true, 5)
	if err != nil {
		t.Fatalf("SearchMemory deleted term: %v", err)
	}
	if delRes != "No matching memories." {
		t.Fatalf("expected deleted memory to be removed from FTS5, got:\n%s", delRes)
	}
}

func TestFTS5QuerySanitization(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	if _, err := store.SaveMemory(ctx, "fact", "OAuth2 token refresh in api/v2", "backend", "auth,oauth2", 0); err != nil {
		t.Fatalf("SaveMemory: %v", err)
	}

	trickyQueries := []string{
		`api/v2`,
		`OAuth2* AND NOT (broken:query)`,
		`"unclosed quote`,
		`--- +++ ^^^ :::`,
		`summary:token OR NEAR(a b)`,
		``,
	}

	for _, q := range trickyQueries {
		if _, err := store.SearchMemory(ctx, q, "", true, 5); err != nil {
			t.Fatalf("SearchMemory(%q) returned FTS5 error: %v", q, err)
		}
	}
}

func TestWALConcurrencyMultiAgent(t *testing.T) {
	_, dir := setupTestStore(t)
	ctx := context.Background()

	const workers = 6
	const writesPerWorker = 10

	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	// Open an independent Store per worker to simulate separate local AI agents
	// sharing engram.db concurrently in WAL mode.
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()

			s, err := OpenStore(dir)
			if err != nil {
				errCh <- fmt.Errorf("worker %d open: %w", workerID, err)
				return
			}
			defer s.Close()

			for i := 0; i < writesPerWorker; i++ {
				summary := fmt.Sprintf("Worker %d completed task %d with wal concurrency", workerID, i)
				if _, err := s.SaveMemory(ctx, "job", summary, "concurrency", "wal,test", 0); err != nil {
					errCh <- fmt.Errorf("worker %d write %d: %w", workerID, i, err)
					return
				}
				if _, err := s.SearchMemory(ctx, "concurrency", "concurrency", false, 5); err != nil {
					errCh <- fmt.Errorf("worker %d read %d: %w", workerID, i, err)
					return
				}
			}
		}(w)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatal(err)
	}

	verifyStore, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("verify OpenStore: %v", err)
	}
	defer verifyStore.Close()

	var count int
	if err := verifyStore.db.QueryRow(`SELECT COUNT(*) FROM memories WHERE project = 'concurrency'`).Scan(&count); err != nil {
		t.Fatalf("count memories: %v", err)
	}
	expected := workers * writesPerWorker
	if count != expected {
		t.Fatalf("expected %d memories, got %d", expected, count)
	}
}

func TestMCPServerEndToEnd(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	server := newMCPServer(store)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)

	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	defer serverSession.Close()

	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer clientSession.Close()

	// 1. get_core_context tool
	coreRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "get_core_context"})
	if err != nil {
		t.Fatalf("CallTool get_core_context: %v", err)
	}
	if len(coreRes.Content) == 0 {
		t.Fatalf("empty get_core_context content")
	}
	coreText := coreRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(coreText, "Prefer Go.") {
		t.Fatalf("unexpected get_core_context output: %s", coreText)
	}

	// 2. engram://core resource
	resRead, err := clientSession.ReadResource(ctx, &mcp.ReadResourceParams{URI: "engram://core"})
	if err != nil {
		t.Fatalf("ReadResource engram://core: %v", err)
	}
	if len(resRead.Contents) == 0 || !strings.Contains(resRead.Contents[0].Text, "Concise, direct.") {
		t.Fatalf("unexpected engram://core resource contents: %+v", resRead.Contents)
	}

	// 3. save_memory tool
	saveRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_memory",
		Arguments: map[string]any{
			"category": "decision",
			"summary":  "Switched Engram from Python to Go for speed",
			"project":  "engram",
			"tags":     "go,mcp",
		},
	})
	if err != nil {
		t.Fatalf("CallTool save_memory: %v", err)
	}
	saveText := saveRes.Content[0].(*mcp.TextContent).Text
	if saveText != "Saved #1" {
		t.Fatalf("expected 'Saved #1', got %q", saveText)
	}

	// 4. search_memory tool
	searchRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "search_memory",
		Arguments: map[string]any{
			"query":   "Python Go speed",
			"project": "engram",
		},
	})
	if err != nil {
		t.Fatalf("CallTool search_memory: %v", err)
	}
	searchText := searchRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(searchText, "[1] (engram | decision |") || !strings.Contains(searchText, "[go,mcp]") {
		t.Fatalf("unexpected search_memory output: %s", searchText)
	}

	// 5. save_memory deduplication
	dupRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_memory",
		Arguments: map[string]any{
			"category": "decision",
			"summary":  "  switched engram from python to go for speed  ",
			"project":  "engram",
		},
	})
	if err != nil {
		t.Fatalf("CallTool save_memory dup: %v", err)
	}
	if got := dupRes.Content[0].(*mcp.TextContent).Text; got != "Already saved as #1" {
		t.Fatalf("expected 'Already saved as #1', got %q", got)
	}

	// 6. save_memory supersedes
	supRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_memory",
		Arguments: map[string]any{
			"category":   "decision",
			"summary":    "Engram uses Go with pure-Go SQLite FTS5",
			"project":    "engram",
			"tags":       "go,sqlite",
			"supersedes": 1,
		},
	})
	if err != nil {
		t.Fatalf("CallTool save_memory supersedes: %v", err)
	}
	if got := supRes.Content[0].(*mcp.TextContent).Text; got != "Saved #2 (superseded #1)" {
		t.Fatalf("expected 'Saved #2 (superseded #1)', got %q", got)
	}

	// 7. list_recent tool
	recentRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "list_recent",
		Arguments: map[string]any{
			"project": "engram",
			"limit":   5,
		},
	})
	if err != nil {
		t.Fatalf("CallTool list_recent: %v", err)
	}
	recentText := recentRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(recentText, "[2] (engram | decision |") || strings.Contains(recentText, "[1] ") {
		t.Fatalf("expected only active memory #2 in list_recent, got:\n%s", recentText)
	}

	// 8. update_memory_status tool
	updRes, err := clientSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "update_memory_status",
		Arguments: map[string]any{
			"memory_id": 2,
			"status":    "archived",
		},
	})
	if err != nil {
		t.Fatalf("CallTool update_memory_status: %v", err)
	}
	updText := updRes.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(updText, "archived") {
		t.Fatalf("unexpected update_memory_status output: %s", updText)
	}
}

func TestSaveMemoryDeduplication(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	r1, err := store.SaveMemory(ctx, "fact", "Use WAL mode for SQLite", "engram", "sqlite", 0)
	if err != nil || r1.Deduplicated {
		t.Fatalf("first save failed: res=%+v err=%v", r1, err)
	}

	// Same project, differing case/whitespace -> deduplicated
	r2, err := store.SaveMemory(ctx, "fact", "  use   wal mode  for sqlite ", "engram", "sqlite", 0)
	if err != nil {
		t.Fatalf("duplicate save error: %v", err)
	}
	if !r2.Deduplicated || r2.ID != r1.ID {
		t.Fatalf("expected deduplicated #%d, got %+v", r1.ID, r2)
	}

	// Different project -> allowed
	r3, err := store.SaveMemory(ctx, "fact", "Use WAL mode for SQLite", "other", "sqlite", 0)
	if err != nil || r3.Deduplicated || r3.ID == r1.ID {
		t.Fatalf("different project should create new row, got res=%+v err=%v", r3, err)
	}

	// Archive original -> re-saving in same project creates a new active row
	if err := store.UpdateMemoryStatus(ctx, r1.ID, "archived"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	r4, err := store.SaveMemory(ctx, "fact", "Use WAL mode for SQLite", "engram", "sqlite", 0)
	if err != nil || r4.Deduplicated || r4.ID == r1.ID {
		t.Fatalf("re-saving archived memory should create new row, got res=%+v err=%v", r4, err)
	}
}

func TestSaveMemorySupersedes(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	oldRes, err := store.SaveMemory(ctx, "decision", "Use Python FastMCP", "engram", "python", 0)
	if err != nil {
		t.Fatalf("save old: %v", err)
	}

	newRes, err := store.SaveMemory(ctx, "decision", "Use Go official MCP SDK", "engram", "go", oldRes.ID)
	if err != nil {
		t.Fatalf("save superseding: %v", err)
	}
	if newRes.Deduplicated || newRes.SupersededID != oldRes.ID {
		t.Fatalf("unexpected supersede result: %+v", newRes)
	}

	var status string
	var supersededBy int64
	if err := store.db.QueryRow(`SELECT status, superseded_by FROM memories WHERE id = ?`, oldRes.ID).Scan(&status, &supersededBy); err != nil {
		t.Fatalf("query superseded row: %v", err)
	}
	if status != "archived" || supersededBy != newRes.ID {
		t.Fatalf("expected old row archived with superseded_by=%d, got status=%q superseded_by=%d", newRes.ID, status, supersededBy)
	}

	// Superseding a non-existent ID must error
	if _, err := store.SaveMemory(ctx, "decision", "Invalid supersede", "engram", "", 9999); err == nil {
		t.Fatalf("expected error when superseding non-existent memory ID")
	}
}

func TestListRecent(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	r1, _ := store.SaveMemory(ctx, "fact", "First item", "projA", "", 0)
	r2, _ := store.SaveMemory(ctx, "fact", "Second item", "projA", "", 0)
	_, _ = store.SaveMemory(ctx, "fact", "Other project item", "projB", "", 0)

	recent, err := store.ListRecent(ctx, "projA", false, 1)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if !strings.Contains(recent, fmt.Sprintf("[%d]", r2.ID)) || strings.Contains(recent, fmt.Sprintf("[%d]", r1.ID)) {
		t.Fatalf("expected only most recent item #%d, got:\n%s", r2.ID, recent)
	}
}

func TestSchemaMigrationAddsSupersededBy(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "engram.db")

	// Create a legacy memories table without superseded_by
	store1, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore initial: %v", err)
	}
	_, err = store1.db.Exec(`
		DROP TRIGGER IF EXISTS memories_ai;
		DROP TRIGGER IF EXISTS memories_ad;
		DROP TRIGGER IF EXISTS memories_au;
		DROP TABLE IF EXISTS memories_fts;
		DROP TABLE IF EXISTS memories;
		CREATE TABLE memories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			category TEXT NOT NULL,
			project TEXT DEFAULT 'general',
			summary TEXT NOT NULL,
			tags TEXT,
			status TEXT DEFAULT 'active',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`)
	if err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	_ = store1.Close()

	// Re-opening must add superseded_by cleanly
	store2, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore migrated (%s): %v", dbPath, err)
	}
	defer store2.Close()

	var count int
	if err := store2.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('memories') WHERE name = 'superseded_by'`).Scan(&count); err != nil {
		t.Fatalf("check migrated column: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected superseded_by column after migration, got count=%d", count)
	}
}

func TestSaveMemoryWordCap(t *testing.T) {
	store, _ := setupTestStore(t)
	ctx := context.Background()

	words29 := strings.Repeat("word ", 29)
	if _, err := store.SaveMemory(ctx, "fact", words29, "proj", "", 0); err != nil {
		t.Fatalf("expected 29 words to succeed, got: %v", err)
	}

	words30 := strings.Repeat("word ", 30)
	if _, err := store.SaveMemory(ctx, "fact", words30, "proj", "", 0); err == nil {
		t.Fatalf("expected 30 words to fail, got nil error")
	}
}
