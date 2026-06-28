// Generated TypeScript types for AgentScope common event schema v1.
// Source of truth: schema/events.schema.json

export type AgentType = "claude-code" | "codex" | "cli";

export type EventType =
  | "SessionStarted"
  | "UserPromptSubmitted"
  | "AgentMessage"
  | "ToolCallStarted"
  | "ToolCallFinished"
  | "FileRead"
  | "FileChanged"
  | "CommandStarted"
  | "CommandFinished"
  | "TestRunDetected"
  | "TestPassed"
  | "TestFailed"
  | "PermissionRequested"
  | "PermissionDenied"
  | "GitDiffSnapshot"
  | "RiskDetected"
  | "SessionFinished"
  | "ErrorOccurred";

export type Severity = "low" | "medium" | "high" | "critical";
export type ChangeType = "create" | "modify" | "delete";
export type SessionStatus = "live" | "finished" | "error";

export interface Event {
  schemaVersion: 1;
  sessionId: string;
  seq: number;
  sessionSeq: number;
  ts: number;        // epoch ms, agent-reported
  ingestedAt: number;
  agent: AgentType;
  eventType: EventType;
  turnId?: string;
  toolUseId?: string;
  payload: Record<string, unknown>;
}

// --- Typed payload shapes ---

export interface SessionStartedPayload {
  cwd: string;
  repoRoot: string;
  model: string;
  permissionMode: string;
  source: "startup" | "resume";
}

export interface UserPromptSubmittedPayload {
  prompt: string;
}

export interface AgentMessagePayload {
  text: string;
}

export interface ToolCallStartedPayload {
  toolName: string;
  toolInput: Record<string, unknown>;
}

export interface ToolCallFinishedPayload {
  toolName: string;
  toolResponseSummary: string;
  ok: boolean;
}

export interface FileReadPayload {
  path: string;
}

export interface FileChangedPayload {
  path: string;
  changeType: ChangeType;
  beforeHash?: string;
  afterHash?: string;
}

export interface CommandStartedPayload {
  command: string;
}

export interface CommandFinishedPayload {
  command: string;
  exitCode: number;
  durationMs: number;
  stdoutHash?: string;
  stderrHash?: string;
}

export interface TestRunDetectedPayload {
  command: string;
  framework: string;
}

export interface TestResultPayload {
  command: string;
  summary: string;
  failedCount?: number;
}

export interface PermissionPayload {
  toolName: string;
  target: string;
  by?: string;
}

export interface RiskDetectedPayload {
  ruleId: string;
  severity: Severity;
  ref?: string;
  message: string;
}

export interface SessionFinishedPayload {
  status: string;
  lastMessageSummary?: string;
}

export interface ErrorOccurredPayload {
  where: string;
  message: string;
}

// --- API response shapes ---

export interface Session {
  id: string;
  agent: AgentType;
  cwd: string;
  repoRoot: string;
  promptSummary: string;
  startedAt: number;
  finishedAt?: number;
  status: SessionStatus;
  filesChanged: number;
  commandsRun: number;
  testsPassed: number;
  testsFailed: number;
  riskCount: number;
  maxSeverity?: Severity;
}

export interface SessionsResponse {
  sessions: Session[];
  nextCursor?: string;
}

export interface EventsResponse {
  events: Event[];
  nextSeq?: number;
}

export interface FileChange {
  sessionId: string;
  eventSeq: number;
  path: string;
  changeType: ChangeType;
  beforeHash?: string;
  afterHash?: string;
  ts: number;
}

export interface DiffContent {
  path: string;
  before: string;
  after: string;
}

export interface CommandRun {
  sessionId: string;
  eventSeq: number;
  command: string;
  exitCode?: number;
  durationMs?: number;
  stdoutHash?: string;
  stderrHash?: string;
  testResult?: "passed" | "failed" | "none";
  ts: number;
}

export interface RiskFinding {
  id: number;
  sessionId: string;
  eventSeq?: number;
  ruleId: string;
  severity: Severity;
  ref?: string;
  message: string;
  createdAt: number;
}
