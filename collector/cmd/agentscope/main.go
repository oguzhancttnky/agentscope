// AgentScope collector daemon.
// Starts the HTTP ingest+API server, Codex rollout tailer, and
// Claude Code project transcript tailer.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	cc "github.com/agentscope/collector/internal/adapters/claudecode"
	cx "github.com/agentscope/collector/internal/adapters/codex"
	"github.com/agentscope/collector/internal/api"
	"github.com/agentscope/collector/internal/ingest"
	"github.com/agentscope/collector/internal/snapshot"
	"github.com/agentscope/collector/internal/store"
)

var version = "dev"

func init() {
	fmt.Printf("AgentScope %s\n", version)
}

func main() {
	port := flag.String("port", envOr("AGENTSCOPE_PORT", "7842"), "HTTP listen port")
	dbPath := flag.String("db", envOr("AGENTSCOPE_DB", defaultDBPath()), "SQLite database path")
	codexDir := flag.String("codex-dir", "", "Codex sessions directory (default: ~/.codex/sessions)")
	claudeDir := flag.String("claude-dir", "", "Claude Code projects directory (default: ~/.claude/projects)")
	noBackfill := flag.Bool("no-backfill", false, "Skip backfilling existing sessions on startup")
	flag.Parse()

	if err := os.MkdirAll(filepath.Dir(*dbPath), 0755); err != nil {
		log.Fatalf("mkdir db dir: %v", err)
	}
	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()
	log.Printf("database: %s", *dbPath)

	// Remove system-injected events stored by older binary versions and
	// restore prompt_summary from surviving real events.
	db.CleanupSpuriousEvents()
	log.Printf("startup cleanup done")

	snap := snapshot.New(db)
	apiServer := api.New(db)
	hub := apiServer.Hub()
	ingestHandler := ingest.New(db, snap, hub)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Helper: convert cc.CommonEvent slice → ingest.
	ccIngest := func(events []cc.CommonEvent) error {
		return ingestHandler.ProcessCommonEvents(events)
	}

	// Helper: convert cx.CommonEvent slice → cc.CommonEvent slice → ingest.
	cxIngest := func(events []cx.CommonEvent) error {
		ccEvents := make([]cc.CommonEvent, len(events))
		for i, e := range events {
			ccEvents[i] = cc.CommonEvent{
				SessionID: e.SessionID, Ts: e.Ts, Agent: e.Agent,
				EventType: e.EventType, TurnID: e.TurnID, ToolUseID: e.ToolUseID,
				Payload:   e.Payload,
			}
		}
		return ingestHandler.ProcessCommonEvents(ccEvents)
	}

	// --- Codex ---
	codexSessionsDir := *codexDir
	if codexSessionsDir == "" {
		codexSessionsDir = cx.FindSessionsDir()
	}

	// --- Claude Code ---
	claudeProjectsDir := *claudeDir
	if claudeProjectsDir == "" {
		claudeProjectsDir = cc.FindProjectsDir()
	}

	// --- HTTP server (starts before backfill so the UI is immediately reachable) ---
	mux := http.NewServeMux()
	mux.Handle("POST /v1/ingest", ingestHandler)
	mux.Handle("/", apiServer)

	srv := &http.Server{
		Addr:    "127.0.0.1:" + *port,
		Handler: mux,
	}

	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	go apiServer.Hub().Run(ctx)

	// Backfill and live-tail run in goroutines so the server accepts requests immediately.
	// Load existing session IDs once so both backfill goroutines can skip them.
	alreadyDone := db.GetSessionIDsWithEvents()

	go func() {
		if !*noBackfill {
			if fi, err := os.Stat(codexSessionsDir); err == nil && fi.IsDir() {
				log.Printf("backfilling Codex sessions from %s", codexSessionsDir)
				if err := cx.BackfillSessions(codexSessionsDir, cxIngest, alreadyDone); err != nil {
					log.Printf("codex backfill warning: %v", err)
				}
				log.Printf("Codex backfill complete")
			}
		}
		if fi, err := os.Stat(codexSessionsDir); err == nil && fi.IsDir() {
			tailer, err := cx.NewTailer(codexSessionsDir, cxIngest)
			if err != nil {
				log.Printf("codex tailer init warning: %v", err)
				return
			}
			log.Printf("watching Codex sessions: %s", codexSessionsDir)
			if err := tailer.Run(ctx); err != nil {
				log.Printf("codex tailer stopped: %v", err)
			}
		}
	}()

	go func() {
		if !*noBackfill {
			if fi, err := os.Stat(claudeProjectsDir); err == nil && fi.IsDir() {
				log.Printf("backfilling Claude Code sessions from %s", claudeProjectsDir)
				if err := cc.BackfillProjects(claudeProjectsDir, ccIngest, alreadyDone); err != nil {
					log.Printf("claude-code backfill warning: %v", err)
				}
				log.Printf("Claude Code backfill complete")
			}
		}
		if fi, err := os.Stat(claudeProjectsDir); err == nil && fi.IsDir() {
			tailer, err := cc.NewProjectTailer(claudeProjectsDir, ccIngest)
			if err != nil {
				log.Printf("claude-code tailer init warning: %v", err)
				return
			}
			log.Printf("watching Claude Code projects: %s", claudeProjectsDir)
			if err := tailer.Run(ctx); err != nil {
				log.Printf("claude-code tailer stopped: %v", err)
			}
		}
	}()

	log.Printf("AgentScope listening on http://127.0.0.1:%s", *port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("listen: %v", err)
	}
	log.Println("AgentScope stopped")
}

func defaultDBPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agentscope", "agentscope.db")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
