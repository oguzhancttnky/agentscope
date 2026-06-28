import type {
  Session,
  SessionsResponse,
  EventsResponse,
  Event as AgentEvent,
  FileChange,
  DiffContent,
  CommandRun,
  RiskFinding,
} from "../types";

const BASE = "/v1";

async function get<T>(path: string): Promise<T> {
  const res = await fetch(BASE + path);
  if (!res.ok) throw new Error(`${res.status} ${res.statusText}`);
  return res.json();
}

export async function fetchSessions(params?: {
  status?: string;
  agent?: string;
  limit?: number;
  cursor?: string;
}): Promise<SessionsResponse> {
  const q = new URLSearchParams();
  if (params?.status) q.set("status", params.status);
  if (params?.agent) q.set("agent", params.agent);
  if (params?.limit) q.set("limit", String(params.limit));
  if (params?.cursor) q.set("cursor", params.cursor);
  const qs = q.toString();
  return get<SessionsResponse>(`/sessions${qs ? "?" + qs : ""}`);
}

export async function fetchSession(id: string): Promise<Session> {
  return get<Session>(`/sessions/${id}`);
}

export async function fetchEvents(
  id: string,
  params?: { type?: string; afterSeq?: number; limit?: number }
): Promise<EventsResponse> {
  const q = new URLSearchParams();
  if (params?.type) q.set("type", params.type);
  if (params?.afterSeq != null) q.set("afterSeq", String(params.afterSeq));
  if (params?.limit) q.set("limit", String(params.limit));
  const qs = q.toString();
  return get<EventsResponse>(`/sessions/${id}/events${qs ? "?" + qs : ""}`);
}

export async function fetchDiffs(id: string): Promise<{ diffs: FileChange[] }> {
  return get(`/sessions/${id}/diffs`);
}

export async function fetchDiff(id: string, eventSeq: number): Promise<DiffContent> {
  return get(`/sessions/${id}/diffs/${eventSeq}`);
}

export async function fetchCommands(id: string): Promise<{ commands: CommandRun[] }> {
  return get(`/sessions/${id}/commands`);
}

export async function fetchCommandOutput(
  id: string,
  eventSeq: number,
  stream: "stdout" | "stderr"
): Promise<{ content: string }> {
  return get(`/sessions/${id}/commands/${eventSeq}/output?stream=${stream}`);
}

export async function fetchRisks(id: string): Promise<{ findings: RiskFinding[] }> {
  return get(`/sessions/${id}/risks`);
}

export async function fetchBlob(hash: string): Promise<string> {
  const res = await fetch(`${BASE}/blobs/${hash}`);
  if (!res.ok) throw new Error(`blob ${hash}: ${res.status}`);
  return res.text();
}

// SSE live stream.
export function createSSEStream(
  id: string,
  afterSeq: number,
  onEvent: (e: AgentEvent) => void,
  onError?: (e: globalThis.Event) => void
): EventSource {
  const es = new EventSource(`${BASE}/sessions/${id}/stream?afterSeq=${afterSeq}`);
  es.onmessage = (msg: MessageEvent<string>) => {
    try {
      onEvent(JSON.parse(msg.data) as AgentEvent);
    } catch {}
  };
  if (onError) es.onerror = onError;
  return es;
}
