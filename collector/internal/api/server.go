// Package api implements the AgentScope HTTP REST API and SSE live stream.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/agentscope/collector/internal/store"
)

// Server is the AgentScope HTTP API server.
type Server struct {
	db   *store.DB
	mux  *http.ServeMux
	sse  *SSEHub
}

// New creates an API server backed by db.
func New(db *store.DB) *Server {
	s := &Server{db: db, mux: http.NewServeMux(), sse: NewSSEHub()}
	s.routes()
	return s
}

// Hub returns the SSE hub so the ingest handler can publish events.
func (s *Server) Hub() *SSEHub { return s.sse }

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// CORS for the local Vite dev server.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /v1/sessions", s.listSessions)
	s.mux.HandleFunc("GET /v1/sessions/{id}", s.getSession)
	s.mux.HandleFunc("GET /v1/sessions/{id}/events", s.listEvents)
	s.mux.HandleFunc("GET /v1/sessions/{id}/stream", s.sseStream)
	s.mux.HandleFunc("GET /v1/sessions/{id}/diffs", s.listDiffs)
	s.mux.HandleFunc("GET /v1/sessions/{id}/diffs/{seq}", s.getDiff)
	s.mux.HandleFunc("GET /v1/sessions/{id}/commands", s.listCommands)
	s.mux.HandleFunc("GET /v1/sessions/{id}/commands/{seq}/output", s.commandOutput)
	s.mux.HandleFunc("GET /v1/sessions/{id}/risks", s.listRisks)
	s.mux.HandleFunc("GET /v1/blobs/{hash}", s.getBlob)
}

// --- Handlers ---

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	jsonOK(w, map[string]string{"status": "ok", "ts": fmt.Sprintf("%d", time.Now().UnixMilli())})
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	sessions, err := s.db.ListSessions(q.Get("status"), q.Get("agent"), limit, q.Get("cursor"))
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	out := make([]map[string]any, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, sessionToMap(s))
	}
	jsonOK(w, map[string]any{"sessions": out})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.db.GetSession(id)
	if err != nil {
		jsonErr(w, err, 404)
		return
	}
	jsonOK(w, sessionToMap(*sess))
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	afterSeq, _ := strconv.ParseInt(q.Get("afterSeq"), 10, 64)
	limit, _ := strconv.ParseInt(q.Get("limit"), 10, 64)
	events, err := s.db.ListEvents(id, q.Get("type"), afterSeq, limit)
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	out := make([]map[string]any, 0, len(events))
	for _, e := range events {
		out = append(out, eventToMap(e))
	}
	nextSeq := int64(0)
	if len(events) > 0 {
		nextSeq = events[len(events)-1].SessionSeq
	}
	jsonOK(w, map[string]any{"events": out, "nextSeq": nextSeq})
}

func (s *Server) sseStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	afterSeq, _ := strconv.ParseInt(r.URL.Query().Get("afterSeq"), 10, 64)

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Send any missed events first.
	missed, _ := s.db.ListEvents(id, "", afterSeq, 500)
	for _, e := range missed {
		writeSSEEvent(w, e)
		flusher.Flush()
	}

	// Subscribe to live events.
	sub := s.sse.Subscribe(id)
	defer s.sse.Unsubscribe(id, sub)

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub:
			if !ok {
				return
			}
			writeSSEEvent(w, ev)
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, e store.EventRow) {
	data, _ := json.Marshal(eventToMap(e))
	fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, data)
}

func (s *Server) listDiffs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	changes, err := s.db.ListFileChanges(id)
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	out := make([]map[string]any, 0, len(changes))
	for _, c := range changes {
		out = append(out, fileChangeToMap(c))
	}
	jsonOK(w, map[string]any{"diffs": out})
}

func (s *Server) getDiff(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	seqStr := r.PathValue("seq")
	seq, _ := strconv.ParseInt(seqStr, 10, 64)

	changes, err := s.db.ListFileChanges(id)
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	var found *store.FileChangeRow
	for i := range changes {
		if changes[i].EventSeq == seq {
			found = &changes[i]
			break
		}
	}
	if found == nil {
		jsonErr(w, fmt.Errorf("diff not found"), 404)
		return
	}

	before := ""
	after := ""
	if found.BeforeHash != nil {
		if b, err := s.db.GetBlob(*found.BeforeHash); err == nil {
			before = string(b)
		}
	}
	if found.AfterHash != nil {
		if b, err := s.db.GetBlob(*found.AfterHash); err == nil {
			after = string(b)
		}
	}

	jsonOK(w, map[string]any{
		"path":   found.Path,
		"before": before,
		"after":  after,
	})
}

func (s *Server) listCommands(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runs, err := s.db.ListCommandRuns(id)
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	out := make([]map[string]any, 0, len(runs))
	for _, c := range runs {
		out = append(out, commandRunToMap(c))
	}
	jsonOK(w, map[string]any{"commands": out})
}

func (s *Server) commandOutput(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	seqStr := r.PathValue("seq")
	seq, _ := strconv.ParseInt(seqStr, 10, 64)
	stream := r.URL.Query().Get("stream") // "stdout" or "stderr"

	runs, err := s.db.ListCommandRuns(id)
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	var found *store.CommandRunRow
	for i := range runs {
		if runs[i].EventSeq == seq {
			found = &runs[i]
			break
		}
	}
	if found == nil {
		jsonErr(w, fmt.Errorf("command not found"), 404)
		return
	}

	var hash *string
	if stream == "stderr" {
		hash = found.StderrHash
	} else {
		hash = found.StdoutHash
	}

	if hash == nil {
		jsonOK(w, map[string]string{"content": ""})
		return
	}
	content, err := s.db.GetBlob(*hash)
	if err != nil {
		jsonErr(w, err, 404)
		return
	}
	jsonOK(w, map[string]string{"content": string(content)})
}

func (s *Server) listRisks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	findings, err := s.db.ListRiskFindings(id)
	if err != nil {
		jsonErr(w, err, 500)
		return
	}
	out := make([]map[string]any, 0, len(findings))
	for _, f := range findings {
		out = append(out, riskToMap(f))
	}
	jsonOK(w, map[string]any{"findings": out})
}

func (s *Server) getBlob(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	content, err := s.db.GetBlob(hash)
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(content)
}

// --- Serialization helpers ---

func sessionToMap(s store.SessionRow) map[string]any {
	m := map[string]any{
		"id":            s.ID,
		"agent":         s.Agent,
		"cwd":           s.Cwd,
		"repoRoot":      s.RepoRoot,
		"promptSummary": s.PromptSummary,
		"startedAt":     s.StartedAt,
		"status":        s.Status,
		"filesChanged":  s.FilesChanged,
		"commandsRun":   s.CommandsRun,
		"testsPassed":   s.TestsPassed,
		"testsFailed":   s.TestsFailed,
		"riskCount":     s.RiskCount,
	}
	if s.FinishedAt != nil {
		m["finishedAt"] = *s.FinishedAt
	}
	if s.MaxSeverity != nil {
		m["maxSeverity"] = *s.MaxSeverity
	}
	return m
}

func eventToMap(e store.EventRow) map[string]any {
	var payload any
	_ = json.Unmarshal(e.Payload, &payload)
	return map[string]any{
		"seq":        e.Seq,
		"sessionId":  e.SessionID,
		"sessionSeq": e.SessionSeq,
		"ts":         e.Ts,
		"ingestedAt": e.IngestedAt,
		"agent":      e.Agent,
		"eventType":  e.Type,
		"turnId":     e.TurnID,
		"toolUseId":  e.ToolUseID,
		"payload":    payload,
	}
}

func fileChangeToMap(c store.FileChangeRow) map[string]any {
	m := map[string]any{
		"sessionId":  c.SessionID,
		"eventSeq":   c.EventSeq,
		"path":       c.Path,
		"changeType": c.ChangeType,
		"ts":         c.Ts,
	}
	if c.BeforeHash != nil {
		m["beforeHash"] = *c.BeforeHash
	}
	if c.AfterHash != nil {
		m["afterHash"] = *c.AfterHash
	}
	return m
}

func commandRunToMap(c store.CommandRunRow) map[string]any {
	m := map[string]any{
		"sessionId": c.SessionID,
		"eventSeq":  c.EventSeq,
		"command":   c.Command,
		"ts":        c.Ts,
	}
	if c.ExitCode != nil {
		m["exitCode"] = *c.ExitCode
	}
	if c.DurationMs != nil {
		m["durationMs"] = *c.DurationMs
	}
	if c.StdoutHash != nil {
		m["stdoutHash"] = *c.StdoutHash
	}
	if c.StderrHash != nil {
		m["stderrHash"] = *c.StderrHash
	}
	if c.TestResult != nil {
		m["testResult"] = *c.TestResult
	}
	return m
}

func riskToMap(f store.RiskFindingRow) map[string]any {
	m := map[string]any{
		"id":        f.ID,
		"sessionId": f.SessionID,
		"ruleId":    f.RuleID,
		"severity":  f.Severity,
		"ref":       f.Ref,
		"message":   f.Message,
		"createdAt": f.CreatedAt,
	}
	if f.EventSeq != nil {
		m["eventSeq"] = *f.EventSeq
	}
	return m
}

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, err error, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// --- SSE Hub ---

// SSEHub manages SSE subscriber channels per session.
type SSEHub struct {
	mu   sync.RWMutex
	subs map[string][]chan store.EventRow
}

// NewSSEHub returns a hub.
func NewSSEHub() *SSEHub {
	return &SSEHub{subs: make(map[string][]chan store.EventRow)}
}

// Subscribe returns a channel that receives new events for sessionID.
func (h *SSEHub) Subscribe(sessionID string) chan store.EventRow {
	ch := make(chan store.EventRow, 64)
	h.mu.Lock()
	h.subs[sessionID] = append(h.subs[sessionID], ch)
	h.mu.Unlock()
	return ch
}

// Unsubscribe removes a channel from the hub.
func (h *SSEHub) Unsubscribe(sessionID string, ch chan store.EventRow) {
	h.mu.Lock()
	defer h.mu.Unlock()
	subs := h.subs[sessionID]
	for i, s := range subs {
		if s == ch {
			h.subs[sessionID] = append(subs[:i], subs[i+1:]...)
			close(ch)
			return
		}
	}
}

// Publish broadcasts an event to all subscribers of the session.
func (h *SSEHub) Publish(sessionID string, e store.EventRow) {
	h.mu.RLock()
	subs := h.subs[sessionID]
	h.mu.RUnlock()
	for _, ch := range subs {
		select {
		case ch <- e:
		default:
			log.Printf("sse: dropped event for %s (subscriber slow)", sessionID)
		}
	}
}

// Run periodically cleans up stale subscriptions.
func (h *SSEHub) Run(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			// nothing special yet
		}
	}
}
