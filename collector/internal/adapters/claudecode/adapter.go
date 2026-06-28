// Package claudecode normalizes Claude Code hook events and transcript JSONL
// lines into the AgentScope common event schema.
//
// Real Claude Code transcript format (as of 2026):
//   - type:"queue-operation" → sessionId field (session identifier)
//   - type:"user"            → message.content[].text, uuid, timestamp
//   - type:"assistant"       → message.content[] (tool_use, text, thinking), uuid, timestamp
//   - type:"last-prompt"     → last user prompt text
//   - type:"ai-title"        → generated session title
//
// Hook stdin format (PreToolUse, PostToolUse, etc.):
//   - hook_event_name, session_id, cwd, tool_name, tool_input, tool_response
package claudecode

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/agentscope/collector/internal/normalize"
)

const AgentName = "claude-code"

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

// --- Hook format (live push path) ---

type hookEvent struct {
	HookEventName  string         `json:"hook_event_name"`
	SessionID      string         `json:"session_id"`
	Cwd            string         `json:"cwd"`
	TranscriptPath string         `json:"transcript_path"`
	ToolName       string         `json:"tool_name"`
	ToolInput      map[string]any `json:"tool_input"`
	ToolResponse   map[string]any `json:"tool_response"`
	Message        map[string]any `json:"message"`
	StopReason     string         `json:"stop_reason"`
	// Wrapper fields added by agentscope-hook binary.
	Source  string `json:"_source"`
	HookEnv string `json:"_hookEnv"`
	HookTs  int64  `json:"_ts"`
}

// ParseHookEvent converts a raw hook stdin JSON object into ≥0 common events.
func ParseHookEvent(raw []byte) ([]CommonEvent, error) {
	var h hookEvent
	if err := json.Unmarshal(raw, &h); err != nil {
		return nil, fmt.Errorf("claudecode: parse hook: %w", err)
	}

	hookName := h.HookEventName
	if hookName == "" {
		hookName = h.HookEnv
	}

	ts := h.HookTs
	if ts == 0 {
		ts = time.Now().UnixMilli()
	}

	sessionID := namespacedID(h.SessionID)
	if sessionID == "" {
		return nil, nil
	}

	var events []CommonEvent

	switch hookName {
	case "SessionStart":
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "SessionStarted",
			Payload: map[string]any{
				"cwd":      h.Cwd,
				"repoRoot": h.Cwd,
				"source":   "startup",
			},
		})

	case "UserPromptSubmit":
		prompt := ""
		if h.Message != nil {
			if content, ok := h.Message["content"].(string); ok {
				prompt = content
			}
		}
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "UserPromptSubmitted",
			Payload:   map[string]any{"prompt": prompt},
		})

	case "PreToolUse":
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "ToolCallStarted",
			Payload: map[string]any{
				"toolName":  h.ToolName,
				"toolInput": h.ToolInput,
			},
		})
		if sem := classifyToolStart(h.ToolName, h.ToolInput, ts, sessionID); sem != nil {
			events = append(events, *sem)
		}

	case "PostToolUse":
		ok := true
		if h.ToolResponse != nil {
			if errVal, exists := h.ToolResponse["error"]; exists && errVal != nil {
				ok = false
			}
		}
		summary := responseText(h.ToolResponse)
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "ToolCallFinished",
			Payload: map[string]any{
				"toolName":            h.ToolName,
				"toolResponseSummary": summary,
				"ok":                  ok,
			},
		})
		if sem := classifyToolFinish(h.ToolName, h.ToolInput, h.ToolResponse, ts, sessionID); sem != nil {
			events = append(events, *sem)
		}

	case "Stop", "SessionEnd":
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "SessionFinished",
			Payload:   map[string]any{"status": "finished", "stopReason": h.StopReason},
		})
	}

	return events, nil
}

// --- Transcript format (backfill/replay path) ---
// Real format (2026): type=user|assistant|queue-operation|ai-title|last-prompt|attachment|file-history-snapshot

type transcriptLine struct {
	Type       string         `json:"type"`
	UUID       string         `json:"uuid"`
	ParentUUID string         `json:"parentUuid"`
	SessionID  string         `json:"sessionId"`
	Timestamp  string         `json:"timestamp"`
	Message    map[string]any `json:"message"`
	Title      string         `json:"title"`
	Cwd        string         `json:"cwd"`
	IsMeta     bool           `json:"isMeta"`
}

// sessionFirstSeen tracks whether we already emitted SessionStarted for a given session ID.
// Keys are namespaced session IDs. Access is single-threaded within a backfill file.
var sessionFirstSeen = make(map[string]bool)

// ParseTranscriptLine normalizes one JSONL line from a Claude Code transcript.
// fileSessionID is the session UUID from the filename (used as fallback).
func ParseTranscriptLine(raw []byte, fileSessionID string) ([]CommonEvent, error) {
	var tl transcriptLine
	if err := json.Unmarshal(raw, &tl); err != nil {
		return nil, err
	}

	ts := parseTs(tl.Timestamp)
	sessionID := tl.SessionID
	if sessionID == "" {
		sessionID = fileSessionID
	}
	sessionID = namespacedID(sessionID)
	if sessionID == "" {
		return nil, nil
	}

	var events []CommonEvent

	// Emit SessionStarted on the very first line we see for this session.
	if !sessionFirstSeen[sessionID] {
		sessionFirstSeen[sessionID] = true
		cwd := tl.Cwd
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "SessionStarted",
			Payload:   map[string]any{"source": "transcript", "cwd": cwd, "repoRoot": cwd},
		})
	}

	switch tl.Type {
	case "queue-operation":
		// Already handled by the first-seen logic above.

	case "user":
		// Skip meta/system messages injected by the IDE or Claude Code runtime.
		if tl.IsMeta {
			break
		}
		prompt := extractMessageText(tl.Message)
		// Skip system-injected content: slash commands, IDE events, tool results.
		if prompt == "" || isSystemPrompt(prompt) {
			break
		}
		events = append(events, CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "UserPromptSubmitted", TurnID: tl.UUID,
			Payload: map[string]any{"prompt": truncate(prompt, 500)},
		})

	case "assistant":
		// Extract thinking, tool_use, and text content from message.content[].
		content := extractContentArray(tl.Message)
		for _, block := range content {
			btype, _ := block["type"].(string)
			switch btype {
			case "thinking":
				thought, _ := block["thinking"].(string)
				if thought != "" {
					events = append(events, CommonEvent{
						SessionID: sessionID, Ts: ts, Agent: AgentName,
						EventType: "AgentThinking", TurnID: tl.UUID,
						Payload: map[string]any{"thinking": truncate(thought, 4000)},
					})
				}
			case "tool_use":
				toolName, _ := block["name"].(string)
				callID, _ := block["id"].(string)
				toolInput, _ := block["input"].(map[string]any)
				if toolInput == nil {
					toolInput = map[string]any{}
				}
				events = append(events, CommonEvent{
					SessionID: sessionID, Ts: ts, Agent: AgentName,
					EventType: "ToolCallStarted", ToolUseID: callID,
					Payload: map[string]any{"toolName": toolName, "toolInput": toolInput},
				})
				if sem := classifyToolStart(toolName, toolInput, ts, sessionID); sem != nil {
					sem.ToolUseID = callID
					events = append(events, *sem)
				}
			}
		}

	case "last-prompt":
		// Last-prompt contains the most recent user prompt text.
		prompt := extractMessageText(tl.Message)
		if prompt == "" {
			// older shape: message is a string
			if s, ok := tl.Message["content"].(string); ok {
				prompt = s
			}
		}
		// Don't emit a duplicate UserPromptSubmitted here — it's already in a "user" entry.
	}

	return events, nil
}

// extractQueueOp returns the operation field without needing a separate unmarshal.
func extractQueueOp(raw []byte) string {
	var probe struct {
		Operation string `json:"operation"`
	}
	_ = json.Unmarshal(raw, &probe)
	return probe.Operation
}

// --- Shared helpers ---

func classifyToolStart(toolName string, toolInput map[string]any, ts int64, sessionID string) *CommonEvent {
	switch normalize.ClassifyTool(toolName, toolInput) {
	case normalize.ClassFileRead:
		path := normalize.ExtractPath(toolInput)
		return &CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "FileRead",
			Payload:   map[string]any{"path": path},
		}
	case normalize.ClassCommand:
		cmd := normalize.ExtractCommand(toolInput)
		return &CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "CommandStarted",
			Payload:   map[string]any{"command": cmd},
		}
	}
	return nil
}

func classifyToolFinish(toolName string, toolInput, toolResponse map[string]any, ts int64, sessionID string) *CommonEvent {
	switch normalize.ClassifyTool(toolName, toolInput) {
	case normalize.ClassFileChanged:
		path := normalize.ExtractPath(toolInput)
		ct := normalize.ExtractChangeType(toolName)
		return &CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "FileChanged",
			Payload:   map[string]any{"path": path, "changeType": ct},
		}
	case normalize.ClassCommand:
		cmd := normalize.ExtractCommand(toolInput)
		exitCode := 0
		var durationMs int64
		if toolResponse != nil {
			if ec, ok := toolResponse["exit_code"].(float64); ok {
				exitCode = int(ec)
			}
			if d, ok := toolResponse["duration_ms"].(float64); ok {
				durationMs = int64(d)
			}
		}
		return &CommonEvent{
			SessionID: sessionID, Ts: ts, Agent: AgentName,
			EventType: "CommandFinished",
			Payload: map[string]any{
				"command": cmd, "exitCode": exitCode, "durationMs": durationMs,
			},
		}
	}
	return nil
}

func namespacedID(id string) string {
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "claude-code:") {
		return id
	}
	return "claude-code:" + id
}

func responseText(r map[string]any) string {
	if r == nil {
		return ""
	}
	for _, k := range []string{"output", "content"} {
		if s, ok := r[k].(string); ok {
			return truncate(s, 200)
		}
	}
	b, _ := json.Marshal(r)
	return truncate(string(b), 200)
}

// extractMessageText pulls plain text from a message object.
// Handles both string content and content-array format.
// Individual text blocks that are system injections (starting with "<") are
// skipped so a message with mixed injection + real prompt still returns the real prompt.
func extractMessageText(msg map[string]any) string {
	if msg == nil {
		return ""
	}
	switch v := msg["content"].(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			blk, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if t, _ := blk["type"].(string); t == "text" {
				if s, ok := blk["text"].(string); ok && !isSystemPrompt(s) {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// extractContentArray returns the content array from a message object.
func extractContentArray(msg map[string]any) []map[string]any {
	arr, _ := msg["content"].([]any)
	var out []map[string]any
	for _, item := range arr {
		if blk, ok := item.(map[string]any); ok {
			out = append(out, blk)
		}
	}
	return out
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

// isSystemPrompt returns true for IDE/runtime injections that are not real user prompts.
// Patterns verified against real ~/.claude transcript data.
func isSystemPrompt(s string) bool {
	// All XML-style injections: <command-name>, <local-command-*, <ide_*, <system, etc.
	if strings.HasPrefix(s, "<") {
		return true
	}
	// Context compaction summary injected by Claude Code when context is compressed.
	if strings.HasPrefix(s, "This session is being continued from") {
		return true
	}
	// Claude Code internal messages.
	if strings.HasPrefix(s, "[Request interrupted") {
		return true
	}
	return false
}
