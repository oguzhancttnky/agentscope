// Code-generated types for AgentScope common event schema v1.
// Source of truth: schema/events.schema.json
package schema

// AgentType identifies the source agent.
type AgentType string

const (
	AgentClaudeCode AgentType = "claude-code"
	AgentCodex      AgentType = "codex"
	AgentCLI        AgentType = "cli"
)

// EventType is the discriminator for payload shape.
type EventType string

const (
	EventSessionStarted      EventType = "SessionStarted"
	EventUserPromptSubmitted EventType = "UserPromptSubmitted"
	EventAgentMessage        EventType = "AgentMessage"
	EventToolCallStarted     EventType = "ToolCallStarted"
	EventToolCallFinished    EventType = "ToolCallFinished"
	EventFileRead            EventType = "FileRead"
	EventFileChanged         EventType = "FileChanged"
	EventCommandStarted      EventType = "CommandStarted"
	EventCommandFinished     EventType = "CommandFinished"
	EventTestRunDetected     EventType = "TestRunDetected"
	EventTestPassed          EventType = "TestPassed"
	EventTestFailed          EventType = "TestFailed"
	EventPermissionRequested EventType = "PermissionRequested"
	EventPermissionDenied    EventType = "PermissionDenied"
	EventGitDiffSnapshot     EventType = "GitDiffSnapshot"
	EventRiskDetected        EventType = "RiskDetected"
	EventSessionFinished     EventType = "SessionFinished"
	EventErrorOccurred       EventType = "ErrorOccurred"
)

// Severity levels for risk findings.
type Severity string

const (
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// ChangeType for FileChanged events.
type ChangeType string

const (
	ChangeCreate ChangeType = "create"
	ChangeModify ChangeType = "modify"
	ChangeDelete ChangeType = "delete"
)

// Event is the wire envelope used both over HTTP and in SQLite.
type Event struct {
	SchemaVersion int            `json:"schemaVersion"`
	SessionID     string         `json:"sessionId"`
	Seq           int64          `json:"seq,omitempty"`
	SessionSeq    int64          `json:"sessionSeq,omitempty"`
	Ts            int64          `json:"ts"`
	IngestedAt    int64          `json:"ingestedAt,omitempty"`
	Agent         AgentType      `json:"agent"`
	EventType     EventType      `json:"eventType"`
	TurnID        string         `json:"turnId,omitempty"`
	ToolUseID     string         `json:"toolUseId,omitempty"`
	Payload       map[string]any `json:"payload"`
}

// --- Payload shapes (used when constructing events programmatically) ---

type PayloadSessionStarted struct {
	Cwd            string `json:"cwd"`
	RepoRoot       string `json:"repoRoot"`
	Model          string `json:"model"`
	PermissionMode string `json:"permissionMode"`
	Source         string `json:"source"` // "startup" | "resume"
}

type PayloadUserPromptSubmitted struct {
	Prompt string `json:"prompt"` // redacted/truncated
}

type PayloadAgentMessage struct {
	Text string `json:"text"`
}

type PayloadToolCallStarted struct {
	ToolName  string         `json:"toolName"`
	ToolInput map[string]any `json:"toolInput"`
}

type PayloadToolCallFinished struct {
	ToolName            string `json:"toolName"`
	ToolResponseSummary string `json:"toolResponseSummary"`
	Ok                  bool   `json:"ok"`
}

type PayloadFileRead struct {
	Path string `json:"path"`
}

type PayloadFileChanged struct {
	Path       string     `json:"path"`
	ChangeType ChangeType `json:"changeType"`
	BeforeHash string     `json:"beforeHash,omitempty"`
	AfterHash  string     `json:"afterHash,omitempty"`
}

type PayloadCommandStarted struct {
	Command string `json:"command"`
}

type PayloadCommandFinished struct {
	Command    string `json:"command"`
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
	StdoutHash string `json:"stdoutHash,omitempty"`
	StderrHash string `json:"stderrHash,omitempty"`
}

type PayloadTestRunDetected struct {
	Command   string `json:"command"`
	Framework string `json:"framework"`
}

type PayloadTestResult struct {
	Command     string `json:"command"`
	Summary     string `json:"summary"`
	FailedCount int    `json:"failedCount,omitempty"`
}

type PayloadPermission struct {
	ToolName string `json:"toolName"`
	Target   string `json:"target"`
	By       string `json:"by,omitempty"` // PermissionDenied only
}

type PayloadRiskDetected struct {
	RuleID   string   `json:"ruleId"`
	Severity Severity `json:"severity"`
	Ref      string   `json:"ref,omitempty"`
	Message  string   `json:"message"`
}

type PayloadSessionFinished struct {
	Status             string `json:"status"`
	LastMessageSummary string `json:"lastMessageSummary,omitempty"`
}

type PayloadErrorOccurred struct {
	Where   string `json:"where"`
	Message string `json:"message"`
}
