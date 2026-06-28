export type AgentType = "claude-code" | "codex" | "cli";
export type Severity = "low" | "medium" | "high" | "critical";
export type ChangeType = "create" | "modify" | "delete";
export type SessionStatus = "live" | "finished" | "error";

export interface Event {
  seq: number;
  sessionId: string;
  sessionSeq: number;
  ts: number;
  ingestedAt: number;
  agent: AgentType;
  eventType: string;
  turnId?: string;
  toolUseId?: string;
  payload: Record<string, unknown>;
}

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
