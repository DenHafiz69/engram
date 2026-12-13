package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var version = "dev"

type GetCoreContextInput struct{}

type SearchMemoryInput struct {
	Query           string `json:"query" jsonschema:"Search query"`
	Project         string `json:"project,omitempty" jsonschema:"Filter by project"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"Include archived memories (default false)"`
	Limit           int    `json:"limit,omitempty" jsonschema:"Max results (default 5)"`
}

type ListRecentInput struct {
	Project         string `json:"project,omitempty" jsonschema:"Filter by project"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"Include archived memories (default false)"`
	Limit           int    `json:"limit,omitempty" jsonschema:"Max results (default 5)"`
}

type SaveMemoryInput struct {
	Category   string `json:"category" jsonschema:"Category: job, decision, preference, bug_fix, or fact"`
	Summary    string `json:"summary" jsonschema:"Telegraphic, high-density fact under 30 words. No conversational filler."`
	Project    string `json:"project,omitempty" jsonschema:"Project name (default general)"`
	Tags       string `json:"tags,omitempty" jsonschema:"Comma-separated tags"`
	Supersedes int64  `json:"supersedes,omitempty" jsonschema:"Optional memory ID to atomically archive and replace"`
}

type UpdateMemoryStatusInput struct {
	MemoryID int64  `json:"memory_id" jsonschema:"Memory ID"`
	Status   string `json:"status" jsonschema:"Status: active or archived"`
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}

func newMCPServer(store *Store) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "engram",
		Version: version,
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_core_context",
		Description: "Return core persona and workflow rules.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ GetCoreContextInput) (*mcp.CallToolResult, any, error) {
		text, err := store.GetCoreContext()
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_memory",
		Description: "Full-text search memories. Returns pipe-delimited matches.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SearchMemoryInput) (*mcp.CallToolResult, any, error) {
		text, err := store.SearchMemory(ctx, in.Query, in.Project, in.IncludeArchived, in.Limit)
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_recent",
		Description: "List most recently updated memories. Returns pipe-delimited entries.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ListRecentInput) (*mcp.CallToolResult, any, error) {
		text, err := store.ListRecent(ctx, in.Project, in.IncludeArchived, in.Limit)
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "save_memory",
		Description: "`summary` MUST be a telegraphic, high-density fact under 30 words (enforced). No conversational filler. Deduplicates active summaries per project; pass `supersedes` to archive and replace an outdated memory.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SaveMemoryInput) (*mcp.CallToolResult, any, error) {
		res, err := store.SaveMemory(ctx, in.Category, in.Summary, in.Project, in.Tags, in.Supersedes)
		if err != nil {
			return nil, nil, err
		}
		if res.Deduplicated {
			return textResult(fmt.Sprintf("Already saved as #%d", res.ID)), nil, nil
		}
		if res.SupersededID > 0 {
			return textResult(fmt.Sprintf("Saved #%d (superseded #%d)", res.ID, res.SupersededID)), nil, nil
		}
		return textResult(fmt.Sprintf("Saved #%d", res.ID)), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_memory_status",
		Description: "Set memory status to active or archived.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateMemoryStatusInput) (*mcp.CallToolResult, any, error) {
		if err := store.UpdateMemoryStatus(ctx, in.MemoryID, in.Status); err != nil {
			return nil, nil, err
		}
		return textResult(fmt.Sprintf("Updated #%d -> %s", in.MemoryID, in.Status)), nil, nil
	})

	server.AddResource(&mcp.Resource{
		URI:         "engram://core",
		Name:        "core",
		Description: "Core persona and workflow context.",
		MIMEType:    "text/markdown",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		text, err := store.GetCoreContext()
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: "text/markdown",
					Text:     text,
				},
			},
		}, nil
	})

	return server
}

func resolveBaseDir(flagDir string) (string, error) {
	if flagDir != "" {
		return flagDir, nil
	}
	if envDir := os.Getenv("ENGRAM_HOME"); envDir != "" {
		return envDir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".engram"), nil
}

func main() {
	log.SetOutput(os.Stderr)

	dirFlag := flag.String("dir", "", "Engram data directory (default ~/.engram or $ENGRAM_HOME)")
	initOnly := flag.Bool("init", false, "Initialize engram.db and exit")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("engram %s\n", version)
		return
	}

	baseDir, err := resolveBaseDir(*dirFlag)
	if err != nil {
		log.Fatalf("engram: %v", err)
	}

	store, err := OpenStore(baseDir)
	if err != nil {
		log.Fatalf("engram: %v", err)
	}
	defer store.Close()

	if *initOnly {
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server := newMCPServer(store)
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatalf("engram: server stopped: %v", err)
	}
}
