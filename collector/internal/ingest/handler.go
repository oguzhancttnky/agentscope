// Package ingest handles the POST /v1/ingest endpoint.
// It normalizes raw hook events, persists them, runs risk rules, and
// broadcasts to SSE subscribers.
package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	cc "github.com/agentscope/collector/internal/adapters/claudecode"
	cx "github.com/agentscope/collector/internal/adapters/codex"
	"github.com/agentscope/collector/internal/normalize"
	"github.com/agentscope/collector/internal/risk"
	"github.com/agentscope/collector/internal/snapshot"
	"github.com/agentscope/collector/internal/store"
)

// Broadcaster notifies SSE subscribers of new events.
type Broadcaster interface {
	Publish(sessionID string, e store.EventRow)
}

// Handler is the HTTP handler for /v1/ingest.
type Handler struct {
	db           *store.DB
	snap         *snapshot.Capturer
	broadcaster  Broadcaster
	stateMu      sync.Mutex
	sessionState map[string]*risk.SessionState
}

// New returns an ingest Handler.
func New(db *store.DB, snap *snapshot.Capturer, broadcaster Broadcaster) *Handler {
	return &Handler{
		db:           db,
		snap:         snap,
		broadcaster:  broadcaster,
		sessionState: make(map[string]*risk.SessionState),
	}
}

// ServeHTTP handles POST /v1/ingest.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}
	r.Body.Close()

	// Accept both single object and array.
	var raws []json.RawMessage
	if err := json.Unmarshal(body, &raws); err != nil {
		raws = []json.RawMessage{body}
	}

	for _, raw := range raws {
		if err := h.processRaw(raw); err != nil {
			log.Printf("ingest: %v", err)
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) processRaw(raw json.RawMessage) error {
	var probe struct {
		Agent  string `json:"agent"`
		Source string `json:"_source"`
	}
	_ = json.Unmarshal(raw, &probe)

	agent := probe.Agent
	if agent == "" && probe.Source == "hook" {
		agent = "claude-code"
	}

	switch agent {
	case "codex":
		cxEvents, err := cx.ParseLine(raw, "")
		if err != nil {
			return fmt.Errorf("codex parse: %w", err)
		}
		for _, e := range cxEvents {
			ev := cc.CommonEvent{
				SessionID: e.SessionID, Ts: e.Ts, Agent: e.Agent,
				EventType: e.EventType, TurnID: e.TurnID, ToolUseID: e.ToolUseID,
				Payload: e.Payload,
			}
			if err := h.persist(ev); err != nil {
				log.Printf("ingest persist: %v", err)
			}
		}
	default:
		events, err := cc.ParseHookEvent(raw)
		if err != nil {
			return fmt.Errorf("claude-code parse: %w", err)
		}
		for _, ev := range events {
			if err := h.persist(ev); err != nil {
				log.Printf("ingest persist: %v", err)
			}
		}
	}
	return nil
}

// ProcessCommonEvents is called by the Codex tailer.
func (h *Handler) ProcessCommonEvents(events []cc.CommonEvent) error {
	for _, ev := range events {
		if err := h.persist(ev); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) persist(ev cc.CommonEvent) error {
	now := time.Now().UnixMilli()

	// Ensure session row exists. Use the event's own timestamp so backfilled
	// sessions get their real start time, not the daemon's wall-clock time.
	_ = h.db.UpsertSession(store.SessionRow{
		ID:        ev.SessionID,
		Agent:     ev.Agent,
		StartedAt: ev.Ts,
		Status:    "live",
	})

	if ev.EventType == "FileChanged" {
		return h.handleFileChanged(ev, now)
	}

	payloadJSON, _ := json.Marshal(ev.Payload)
	row := store.EventRow{
		SessionID:  ev.SessionID,
		Ts:         ev.Ts,
		IngestedAt: now,
		Agent:      ev.Agent,
		Type:       ev.EventType,
		TurnID:     ev.TurnID,
		ToolUseID:  ev.ToolUseID,
		Payload:    payloadJSON,
	}

	seq, err := h.db.InsertEvent(row)
	if err != nil {
		return err
	}
	row.Seq = seq

	h.sideEffects(ev, seq, now)

	if h.broadcaster != nil {
		row.SessionSeq, _ = h.db.GetLatestEventSeq(ev.SessionID)
		h.broadcaster.Publish(ev.SessionID, row)
	}
	return nil
}

func (h *Handler) handleFileChanged(ev cc.CommonEvent, now int64) error {
	path, _ := ev.Payload["path"].(string)
	changeType, _ := ev.Payload["changeType"].(string)
	if changeType == "" {
		changeType = "modify"
	}

	// Capture current (pre-write) content as "before" if possible.
	var beforeHash, afterHash *string
	if changeType != "create" && path != "" {
		if bh, err := h.snap.CaptureFile(path); err == nil {
			beforeHash = &bh
		}
	}

	payloadJSON, _ := json.Marshal(ev.Payload)
	row := store.EventRow{
		SessionID:  ev.SessionID,
		Ts:         ev.Ts,
		IngestedAt: now,
		Agent:      ev.Agent,
		Type:       ev.EventType,
		TurnID:     ev.TurnID,
		ToolUseID:  ev.ToolUseID,
		Payload:    payloadJSON,
	}
	seq, err := h.db.InsertEvent(row)
	if err != nil {
		return err
	}

	// Capture after-write content (file already written by the time PostToolUse fires).
	if changeType != "delete" && path != "" {
		if ah, err := h.snap.CaptureFile(path); err == nil {
			afterHash = &ah
		}
	}

	_ = h.db.InsertFileChange(store.FileChangeRow{
		SessionID:  ev.SessionID,
		EventSeq:   seq,
		Path:       path,
		ChangeType: changeType,
		BeforeHash: beforeHash,
		AfterHash:  afterHash,
	})

	// Risk checks.
	isWrite := changeType != ""
	for _, f := range risk.CheckFilePath(path, isWrite) {
		_ = risk.StoreFinding(h.db, ev.SessionID, &seq, f)
		_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 0, 1, f.Severity)
	}
	_ = h.db.IncrSessionCounters(ev.SessionID, 1, 0, 0, 0, 0, "")

	// Behavioral state.
	st := h.getState(ev.SessionID)
	for _, f := range st.OnFileChanged(path) {
		_ = risk.StoreFinding(h.db, ev.SessionID, &seq, f)
		_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 0, 1, f.Severity)
	}

	if h.broadcaster != nil {
		row.Seq = seq
		h.broadcaster.Publish(ev.SessionID, row)
	}
	return nil
}

func (h *Handler) sideEffects(ev cc.CommonEvent, seq int64, now int64) {
	st := h.getState(ev.SessionID)

	switch ev.EventType {
	case "SessionStarted":
		cwd, _ := ev.Payload["cwd"].(string)
		repoRoot, _ := ev.Payload["repoRoot"].(string)
		_ = h.db.UpsertSession(store.SessionRow{
			ID:        ev.SessionID,
			Agent:     ev.Agent,
			Cwd:       cwd,
			RepoRoot:  repoRoot,
			StartedAt: ev.Ts,
			Status:    "live",
		})

	case "UserPromptSubmitted":
		prompt, _ := ev.Payload["prompt"].(string)
		sess, _ := h.db.GetSession(ev.SessionID)
		if sess != nil && sess.PromptSummary == "" {
			_, _ = h.db.SQL().Exec(`UPDATE sessions SET prompt_summary=? WHERE id=?`,
				truncate(prompt, 200), ev.SessionID)
		}

	case "CommandStarted":
		cmd, _ := ev.Payload["command"].(string)
		for _, f := range risk.CheckCommand(cmd) {
			_ = risk.StoreFinding(h.db, ev.SessionID, &seq, f)
			_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 0, 1, f.Severity)
		}
		if fw, ok := normalize.DetectTestRunner(cmd); ok {
			_ = h.emitEvent(ev.SessionID, ev.Agent, "TestRunDetected", ev.Ts, ev.TurnID, "",
				map[string]any{"command": cmd, "framework": fw})
		}
		st.OnToolCallAfterFail()

	case "CommandFinished":
		cmd, _ := ev.Payload["command"].(string)
		exitCode := 0
		if ec, ok := ev.Payload["exitCode"].(float64); ok {
			exitCode = int(ec)
		}
		var durationMs int64
		if d, ok := ev.Payload["durationMs"].(float64); ok {
			durationMs = int64(d)
		}

		var stdoutHash, stderrHash *string
		stdout, _ := ev.Payload["stdout"].(string)
		stderr, _ := ev.Payload["stderr"].(string)
		if stdout != "" {
			if h2, err := h.snap.StoreRaw([]byte(stdout)); err == nil {
				stdoutHash = &h2
			}
		}
		if stderr != "" {
			if h2, err := h.snap.StoreRaw([]byte(stderr)); err == nil {
				stderrHash = &h2
			}
		}

		var testResult *string
		if _, ok := normalize.DetectTestRunner(cmd); ok {
			tr := normalize.ParseTestResult(exitCode, stdout, stderr)
			testResult = &tr
			if tr == "passed" {
				st.OnTestPassed()
				_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 1, 0, 0, "")
			} else if tr == "failed" {
				for _, f := range st.OnTestFailed(cmd) {
					_ = risk.StoreFinding(h.db, ev.SessionID, &seq, f)
					_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 0, 1, f.Severity)
				}
				_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 1, 0, "")
			}
		}

		if exitCode != 0 {
			st.OnCommandFailed()
		} else {
			st.OnCommandSucceeded()
		}

		_ = h.db.InsertCommandRun(store.CommandRunRow{
			SessionID:  ev.SessionID,
			EventSeq:   seq,
			Command:    cmd,
			ExitCode:   &exitCode,
			DurationMs: &durationMs,
			StdoutHash: stdoutHash,
			StderrHash: stderrHash,
			TestResult: testResult,
		})
		_ = h.db.IncrSessionCounters(ev.SessionID, 0, 1, 0, 0, 0, "")

	case "SessionFinished":
		for _, f := range st.FinalizeFindings() {
			_ = risk.StoreFinding(h.db, ev.SessionID, nil, f)
			_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 0, 1, f.Severity)
		}
		_ = h.db.UpdateSessionStatus(ev.SessionID, "finished", now)
		h.deleteState(ev.SessionID)

	case "FileRead":
		path, _ := ev.Payload["path"].(string)
		for _, f := range risk.CheckFilePath(path, false) {
			_ = risk.StoreFinding(h.db, ev.SessionID, &seq, f)
			_ = h.db.IncrSessionCounters(ev.SessionID, 0, 0, 0, 0, 1, f.Severity)
		}
	}
}

func (h *Handler) emitEvent(sessionID, agent, evType string, ts int64, turnID, toolUseID string, payload map[string]any) error {
	payloadJSON, _ := json.Marshal(payload)
	_, err := h.db.InsertEvent(store.EventRow{
		SessionID:  sessionID,
		Ts:         ts,
		IngestedAt: time.Now().UnixMilli(),
		Agent:      agent,
		Type:       evType,
		TurnID:     turnID,
		ToolUseID:  toolUseID,
		Payload:    payloadJSON,
	})
	return err
}

func (h *Handler) getState(sessionID string) *risk.SessionState {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	if st, ok := h.sessionState[sessionID]; ok {
		return st
	}
	st := risk.NewSessionState()
	h.sessionState[sessionID] = st
	return st
}

func (h *Handler) deleteState(sessionID string) {
	h.stateMu.Lock()
	delete(h.sessionState, sessionID)
	h.stateMu.Unlock()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// NopBroadcaster is a broadcaster that does nothing.
type NopBroadcaster struct{}

func (NopBroadcaster) Publish(_ string, _ store.EventRow) {}

// EnvPort returns the collector port.
func EnvPort() string {
	if p := os.Getenv("AGENTSCOPE_PORT"); p != "" {
		return p
	}
	return "7842"
}

// Suppress unused import warning.
var _ = strings.HasPrefix
