// Package codex tails Codex CLI rollout JSONL files and normalizes them into
// the AgentScope common event schema.
//
// Real Codex rollout format (as of 2026):
//   - type:"session_meta"  → payload.id, payload.cwd, payload.timestamp
//   - type:"event_msg"     → payload.type: user_message|agent_message|task_started|task_complete
//   - type:"response_item" → payload.type: function_call|function_call_output|message|reasoning
//
// Tool names seen in practice: exec_command, write_stdin, apply_patch.
// File read/write is done via exec_command shell commands (cat, cp, etc.)
// or apply_patch; we detect them via command content heuristics.
package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/agentscope/collector/internal/normalize"
)

const AgentName = "codex"

// CommonEvent is the adapter output type.
type CommonEvent struct {
	SessionID string
	Ts        int64
	Agent     string
	EventType string
	TurnID    string
	ToolUseID string
	Payload   map[string]any
}

// --- Real rollout line shapes ---

type rolloutLine struct {
	Timestamp string         `json:"timestamp"` // ISO-8601
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload"`
}

// ParseLine normalizes one Codex rollout JSONL line into ≥0 common events.
// fileSessionID is used when the line doesn't carry its own session id.
func ParseLine(raw []byte, fileSessionID string) ([]CommonEvent, error) {
	var line rolloutLine
	if err := json.Unmarshal(raw, &line); err != nil {
		return nil, err
	}

	ts := parseTs(line.Timestamp)
	p := line.Payload
	if p == nil {
		p = map[string]any{}
	}

	// Derive session ID: session_meta carries it, others inherit fileSessionID.
	sessionID := fileSessionID
	if id, _ := p["id"].(string); id != "" && line.Type == "session_meta" {
		sessionID = id
	}
	if sessionID == "" {
		return nil, nil
	}
	if !strings.HasPrefix(sessionID, "codex:") {
		sessionID = "codex:" + sessionID
	}

	switch line.Type {
	case "session_meta":
		cwd, _ := p["cwd"].(string)
		return []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "SessionStarted",
			Payload: map[string]any{
				"cwd":      cwd,
				"repoRoot": cwd,
				"source":   "startup",
			},
		}}, nil

	case "event_msg":
		return parseEventMsg(sessionID, ts, p)

	case "response_item":
		return parseResponseItem(sessionID, ts, p)
	}

	return nil, nil
}

func parseEventMsg(sessionID string, ts int64, p map[string]any) ([]CommonEvent, error) {
	evType, _ := p["type"].(string)
	switch evType {
	case "user_message":
		msg, _ := p["message"].(string)
		msg = extractCodexPrompt(msg)
		if msg == "" {
			return nil, nil
		}
		return []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "UserPromptSubmitted",
			Payload:   map[string]any{"prompt": truncate(msg, 500)},
		}}, nil

	case "agent_message":
		msg, _ := p["message"].(string)
		return []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "AgentMessage",
			Payload:   map[string]any{"text": truncate(msg, 500)},
		}}, nil

	case "task_started":
		turnID, _ := p["turn_id"].(string)
		return []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName, TurnID: turnID,
			EventType: "ToolCallStarted",
			Payload:   map[string]any{"toolName": "turn", "toolInput": map[string]any{}},
		}}, nil

	case "task_complete":
		return []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "SessionFinished",
			Payload:   map[string]any{"status": "finished"},
		}}, nil
	}
	return nil, nil
}

func parseResponseItem(sessionID string, ts int64, p map[string]any) ([]CommonEvent, error) {
	itemType, _ := p["type"].(string)
	switch itemType {
	case "function_call":
		toolName, _ := p["name"].(string)
		callID, _ := p["call_id"].(string)
		argsStr, _ := p["arguments"].(string)
		var toolInput map[string]any
		_ = json.Unmarshal([]byte(argsStr), &toolInput)
		if toolInput == nil {
			toolInput = map[string]any{}
		}

		events := []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName, ToolUseID: callID,
			EventType: "ToolCallStarted",
			Payload:   map[string]any{"toolName": toolName, "toolInput": toolInput},
		}}

		// Classify semantic event.
		switch toolName {
		case "exec_command":
			cmd := extractCodexCmd(toolInput)
			events = append(events, CommonEvent{
				SessionID: sessionID, Ts: ts, Agent: AgentName, ToolUseID: callID,
				EventType: "CommandStarted",
				Payload:   map[string]any{"command": cmd},
			})
		case "apply_patch":
			path := extractPatchPath(toolInput)
			events = append(events, CommonEvent{
				SessionID: sessionID, Ts: ts, Agent: AgentName, ToolUseID: callID,
				EventType: "FileChanged",
				Payload:   map[string]any{"path": path, "changeType": "modify"},
			})
		}

		return events, nil

	case "function_call_output":
		callID, _ := p["call_id"].(string)
		output, _ := p["output"].(string)

		// Parse exit code from Codex output format:
		// "Process exited with code 0\n..."
		exitCode := parseExitCode(output)
		cmd := "" // We don't have the cmd here; correlate via callID in a stateful parser.

		events := []CommonEvent{{
			SessionID: sessionID, Ts: ts, Agent: AgentName, ToolUseID: callID,
			EventType: "ToolCallFinished",
			Payload: map[string]any{
				"toolResponseSummary": truncate(output, 200),
				"ok":                  exitCode == 0,
			},
		}, {
			SessionID: sessionID, Ts: ts, Agent: AgentName, ToolUseID: callID,
			EventType: "CommandFinished",
			Payload: map[string]any{
				"command":  cmd,
				"exitCode": exitCode,
				"stdout":   output,
			},
		}}
		return events, nil
	}

	return nil, nil
}

// extractCodexCmd gets the command from exec_command toolInput.
// Codex uses {"cmd": "..."} in the arguments.
func extractCodexCmd(input map[string]any) string {
	for _, k := range []string{"cmd", "command", "input"} {
		if v, ok := input[k].(string); ok {
			return v
		}
	}
	return ""
}

// extractPatchPath tries to get the path from an apply_patch toolInput.
func extractPatchPath(input map[string]any) string {
	if p := normalize.ExtractPath(input); p != "" {
		return p
	}
	// Codex apply_patch may embed path in patch text.
	if patch, ok := input["patch"].(string); ok {
		for _, line := range strings.Split(patch, "\n") {
			if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
				parts := strings.Fields(line)
				if len(parts) >= 2 {
					p := parts[1]
					p = strings.TrimPrefix(p, "a/")
					p = strings.TrimPrefix(p, "b/")
					if p != "/dev/null" {
						return p
					}
				}
			}
		}
	}
	return ""
}

// parseExitCode extracts exit code from Codex output text.
// Codex formats: "Process exited with code 0" or "Exit code: 1"
func parseExitCode(output string) int {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if code, ok := parseIntAfter(line, "Process exited with code "); ok {
			return code
		}
		if code, ok := parseIntAfter(line, "Exit code: "); ok {
			return code
		}
	}
	return 0
}

// parseIntAfter strips prefix and parses the leading integer from s.
func parseIntAfter(s, prefix string) (int, bool) {
	rest, found := strings.CutPrefix(s, prefix)
	if !found {
		return 0, false
	}
	// Take only digits (possibly negative).
	end := 0
	if end < len(rest) && (rest[end] == '-' || rest[end] == '+') {
		end++
	}
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	n := 0
	neg := false
	start := 0
	if rest[0] == '-' {
		neg = true
		start = 1
	} else if rest[0] == '+' {
		start = 1
	}
	for i := start; i < end; i++ {
		n = n*10 + int(rest[i]-'0')
	}
	if neg {
		n = -n
	}
	return n, true
}

func parseTs(iso string) int64 {
	if iso == "" {
		return time.Now().UnixMilli()
	}
	t, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		t, err = time.Parse(time.RFC3339, iso)
	}
	if err != nil {
		return time.Now().UnixMilli()
	}
	return t.UnixMilli()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// extractCodexPrompt strips the IDE context preamble that Codex injects before
// the real user request. Format:
//
//	# Context from my IDE setup:\n...\n## My request for Codex:\n<real prompt>
//
// If the preamble is present but there is no request section, return "" so
// the event is dropped (pure IDE-context-only messages carry no real prompt).
func extractCodexPrompt(msg string) string {
	const preamble = "# Context from my IDE setup:"
	const requestMark = "## My request for Codex:\n"

	if !strings.HasPrefix(msg, preamble) {
		return msg
	}
	idx := strings.Index(msg, requestMark)
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(msg[idx+len(requestMark):])
}

// --- Stateful session parser for proper callID correlation ---

// SessionParser tracks function_call→function_call_output pairs and the real session ID.
type SessionParser struct {
	pendingCalls    map[string]string // callID → cmd
	realSessionID   string            // set from session_meta; overrides fileSessionID
}

func NewSessionParser() *SessionParser {
	return &SessionParser{pendingCalls: make(map[string]string)}
}

// ParseLineStateful is like ParseLine but:
//   - learns the real session ID from session_meta and re-tags all events,
//   - correlates CommandStarted→CommandFinished via callID.
func (sp *SessionParser) ParseLineStateful(raw []byte, fileSessionID string) ([]CommonEvent, error) {
	// Use the real session ID once we've seen session_meta.
	effectiveSessionID := fileSessionID
	if sp.realSessionID != "" {
		effectiveSessionID = sp.realSessionID
	}

	events, err := ParseLine(raw, effectiveSessionID)
	if err != nil {
		return nil, err
	}

	for i := range events {
		ev := &events[i]

		// If this is the first SessionStarted, capture the real ID.
		if ev.EventType == "SessionStarted" && sp.realSessionID == "" {
			sp.realSessionID = ev.SessionID
		}

		// Retag all events to the real session ID now that we know it.
		if sp.realSessionID != "" {
			ev.SessionID = sp.realSessionID
		}

		// Correlate call IDs for proper command pairing.
		switch ev.EventType {
		case "CommandStarted":
			if callID := ev.ToolUseID; callID != "" {
				if cmd, _ := ev.Payload["command"].(string); cmd != "" {
					sp.pendingCalls[callID] = cmd
				}
			}
		case "CommandFinished":
			if callID := ev.ToolUseID; callID != "" {
				if cmd, ok := sp.pendingCalls[callID]; ok {
					ev.Payload["command"] = cmd
					delete(sp.pendingCalls, callID)
				}
			}
		}
	}
	return events, nil
}

// --- Tailer ---

// EventHandler is called for each batch of normalized events.
type EventHandler func([]CommonEvent) error

// Tailer watches a Codex sessions directory and tails rollout JSONL files.
type Tailer struct {
	dir     string
	handler EventHandler
	watcher *fsnotify.Watcher
	mu      sync.Mutex
	tailed  map[string]int64 // path → bytes consumed
	parsers map[string]*SessionParser
}

// NewTailer creates a Tailer that watches dir.
func NewTailer(dir string, handler EventHandler) (*Tailer, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &Tailer{
		dir:     dir,
		handler: handler,
		watcher: w,
		tailed:  make(map[string]int64),
		parsers: make(map[string]*SessionParser),
	}, nil
}

// Run starts the tailer and blocks until ctx is cancelled.
func (t *Tailer) Run(ctx context.Context) error {
	// Walk existing files (backfill).
	_ = filepath.WalkDir(t.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && path != t.dir {
			_ = t.watcher.Add(path)
			return nil
		}
		if isRolloutFile(path) {
			_ = t.tailFile(path, 0)
		}
		return nil
	})
	_ = t.watcher.Add(t.dir)

	for {
		select {
		case <-ctx.Done():
			return t.watcher.Close()
		case ev, ok := <-t.watcher.Events:
			if !ok {
				return nil
			}
			if ev.Has(fsnotify.Create) {
				fi, _ := os.Stat(ev.Name)
				if fi != nil && fi.IsDir() {
					_ = t.watcher.Add(ev.Name)
				} else if isRolloutFile(ev.Name) {
					t.mu.Lock()
					t.tailed[ev.Name] = 0
					t.mu.Unlock()
					_ = t.tailFile(ev.Name, 0)
				}
			} else if ev.Has(fsnotify.Write) && isRolloutFile(ev.Name) {
				t.mu.Lock()
				offset := t.tailed[ev.Name]
				t.mu.Unlock()
				_ = t.tailFile(ev.Name, offset)
			}
		case _, ok := <-t.watcher.Errors:
			if !ok {
				return nil
			}
		}
	}
}

func (t *Tailer) getParser(path string) *SessionParser {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p, ok := t.parsers[path]; ok {
		return p
	}
	p := NewSessionParser()
	t.parsers[path] = p
	return p
}

func (t *Tailer) tailFile(path string, offset int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	}

	fileSessionID := rolloutID(filepath.Base(path))
	parser := t.getParser(path)

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 512*1024), 64<<20)
	newOffset := offset

	for scanner.Scan() {
		b := scanner.Bytes()
		newOffset += int64(len(b)) + 1
		line := strings.TrimSpace(string(b))
		if line == "" {
			continue
		}
		events, err := parser.ParseLineStateful([]byte(line), fileSessionID)
		if err != nil || len(events) == 0 {
			continue
		}
		_ = t.handler(events)
	}

	t.mu.Lock()
	t.tailed[path] = newOffset
	t.mu.Unlock()
	return scanner.Err()
}

func isRolloutFile(path string) bool {
	base := filepath.Base(path)
	return strings.HasPrefix(base, "rollout-") && strings.HasSuffix(base, ".jsonl")
}

func rolloutID(filename string) string {
	s := strings.TrimPrefix(filename, "rollout-")
	s = strings.TrimSuffix(s, ".jsonl")
	// Format: "YYYY-MM-DDTHH-MM-SS-<uuid36>"
	// The datetime prefix is always 19 chars ("2026-03-27T00-59-34"), followed by "-".
	// UUID starts at position 20.
	if len(s) > 20 {
		return s[20:]
	}
	return s
}

// FindSessionsDir returns the default Codex sessions directory.
func FindSessionsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "sessions")
}

// BackfillSessions replays all existing rollout files in dir through handler.
// skip is a set of already-processed namespaced session IDs ("codex:<id>") to
// omit; pass nil to process all.
func BackfillSessions(dir string, handler EventHandler, skip map[string]bool) error {
	var files []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if isRolloutFile(path) {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)

	for _, f := range files {
		sid := "codex:" + rolloutID(filepath.Base(f))
		if skip[sid] {
			continue // already have events for this session
		}
		parser := NewSessionParser()
		if err := tailFileOnce(f, parser, handler); err != nil {
			return err
		}
	}
	return nil
}

func tailFileOnce(path string, parser *SessionParser, handler EventHandler) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	fileSessionID := rolloutID(filepath.Base(path))
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 512*1024), 64<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		events, err := parser.ParseLineStateful([]byte(line), fileSessionID)
		if err != nil || len(events) == 0 {
			continue
		}
		_ = handler(events)
	}
	return scanner.Err()
}
