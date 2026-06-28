import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { fetchSessions } from "../api/client";
import type { Session, Severity } from "../types";
import { SeverityChip } from "../components/SeverityChip";

// ── Formatting helpers ─────────────────────────────────────────────────────

function relativeTime(ts: number): string {
  const diff = Date.now() - ts;
  if (diff < 60_000) return "just now";
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)}m ago`;
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)}h ago`;
  return `${Math.floor(diff / 86_400_000)}d ago`;
}

function duration(s: Session): string {
  const end = s.finishedAt ?? Date.now();
  const ms = end - s.startedAt;
  if (ms < 60_000) return `${Math.round(ms / 1000)}s`;
  if (ms < 3_600_000) return `${Math.round(ms / 60_000)}m`;
  return `${Math.round(ms / 3_600_000)}h`;
}

function shortId(id: string): string {
  // Strip namespace prefix (e.g. "claude-code:", "codex:") and return last 8 chars.
  const raw = id.includes(":") ? id.split(":").slice(1).join(":") : id;
  return raw.slice(-8);
}

function projectName(cwd: string): string {
  if (!cwd) return "";
  const parts = cwd.replace(/\\/g, "/").split("/").filter(Boolean);
  return parts[parts.length - 1] ?? "";
}

function cleanPrompt(raw: string): string {
  if (!raw) return "";
  // Strip residual XML-style injections that may have leaked from older DB rows.
  if (raw.startsWith("<") || raw.startsWith("[Request interrupted")) return "";
  if (raw.startsWith("This session is being continued from")) return "";
  // Strip Markdown heading blocks (Codex IDE context without extraction).
  if (raw.startsWith("# Context from my IDE")) return "";
  return raw;
}

// ── Agent badge ────────────────────────────────────────────────────────────

const AGENT_LABELS: Record<string, string> = {
  "claude-code": "Claude Code",
  codex: "Codex",
  cli: "CLI",
};

function AgentBadge({ agent }: { agent: string }) {
  const label = AGENT_LABELS[agent] ?? agent;
  const cls =
    agent === "claude-code"
      ? "bg-violet-900/60 text-violet-300 border border-violet-700"
      : agent === "codex"
      ? "bg-blue-900/60 text-blue-300 border border-blue-700"
      : "bg-zinc-700/60 text-zinc-300 border border-zinc-600";
  return <span className={`px-1.5 py-0.5 rounded text-xs font-medium ${cls}`}>{label}</span>;
}

// ── Status dot ─────────────────────────────────────────────────────────────

function StatusDot({ status }: { status: string }) {
  if (status === "live")
    return (
      <span className="flex items-center gap-1 text-green-400 text-xs">
        <span className="w-1.5 h-1.5 rounded-full bg-green-400 animate-pulse" />
        live
      </span>
    );
  if (status === "error") return <span className="text-red-400 text-xs">error</span>;
  return <span className="text-zinc-600 text-xs">done</span>;
}

// ── Main component ─────────────────────────────────────────────────────────

export function SessionList() {
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["sessions"],
    queryFn: () => fetchSessions({ limit: 100 }),
    refetchInterval: 5000,
  });

  if (isLoading)
    return <div className="text-zinc-500 text-sm p-4">Loading sessions…</div>;
  if (error)
    return <div className="text-red-400 text-sm p-4">Error: {String(error)}</div>;

  const sessions = data?.sessions ?? [];

  // Group by agent for counts
  const byAgent: Record<string, number> = {};
  sessions.forEach((s) => { byAgent[s.agent] = (byAgent[s.agent] ?? 0) + 1; });

  return (
    <div>
      {/* Header */}
      <div className="flex items-center justify-between mb-4">
        <div className="flex items-center gap-3">
          <h1 className="text-sm font-bold text-zinc-200">Sessions</h1>
          <span className="text-xs text-zinc-600">{sessions.length} total</span>
          {Object.entries(byAgent).map(([agent, count]) => (
            <span key={agent} className="text-xs text-zinc-500">
              {AGENT_LABELS[agent] ?? agent}: <span className="text-zinc-300">{count}</span>
            </span>
          ))}
        </div>
        <button
          onClick={() => refetch()}
          className="text-xs text-zinc-500 hover:text-zinc-300 px-2 py-1 rounded border border-zinc-800 transition-colors"
        >
          refresh
        </button>
      </div>

      {sessions.length === 0 && (
        <div className="text-zinc-600 text-sm border border-zinc-800 rounded p-10 text-center">
          <div className="text-2xl mb-2">📭</div>
          <div>No sessions yet.</div>
          <div className="text-xs mt-1 text-zinc-700">
            Start a Claude Code or Codex session — data backfills automatically from ~/.claude and ~/.codex.
          </div>
        </div>
      )}

      {sessions.length > 0 && (
        <div className="border border-zinc-800 rounded overflow-hidden">
          <table className="w-full text-xs">
            <thead className="bg-zinc-900 border-b border-zinc-800">
              <tr>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Agent</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Prompt</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Project</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">When</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Duration</th>
                <th className="text-right px-3 py-2 text-zinc-500 font-medium">Files</th>
                <th className="text-right px-3 py-2 text-zinc-500 font-medium">Cmds</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Tests</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Risk</th>
                <th className="text-left px-3 py-2 text-zinc-500 font-medium">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-800/50">
              {sessions.map((s) => {
                const prompt = cleanPrompt(s.promptSummary);
                const project = projectName(s.cwd);
                return (
                  <tr key={s.id} className="hover:bg-zinc-900/40 transition-colors">
                    <td className="px-3 py-2 whitespace-nowrap">
                      <AgentBadge agent={s.agent} />
                    </td>

                    <td className="px-3 py-2 max-w-xs">
                      <Link
                        to={`/s/${encodeURIComponent(s.id)}`}
                        className="block group"
                        title={prompt || s.promptSummary}
                      >
                        {prompt ? (
                          <span className="text-blue-400 group-hover:underline truncate block leading-snug">
                            {prompt}
                          </span>
                        ) : (
                          <span className="text-zinc-600 italic group-hover:text-zinc-400">
                            (no prompt) ·{" "}
                            <span className="font-mono not-italic text-zinc-700">
                              {shortId(s.id)}
                            </span>
                          </span>
                        )}
                      </Link>
                    </td>

                    <td className="px-3 py-2 whitespace-nowrap">
                      {project ? (
                        <span className="text-zinc-400 font-mono">{project}</span>
                      ) : (
                        <span className="text-zinc-700">—</span>
                      )}
                    </td>

                    <td className="px-3 py-2 whitespace-nowrap">
                      <span className="text-zinc-400" title={new Date(s.startedAt).toLocaleString()}>
                        {relativeTime(s.startedAt)}
                      </span>
                    </td>

                    <td className="px-3 py-2 whitespace-nowrap text-zinc-500">
                      {duration(s)}
                    </td>

                    <td className="px-3 py-2 text-right">
                      {s.filesChanged > 0 ? (
                        <span className="text-cyan-400">{s.filesChanged}</span>
                      ) : (
                        <span className="text-zinc-700">—</span>
                      )}
                    </td>

                    <td className="px-3 py-2 text-right">
                      {s.commandsRun > 0 ? (
                        <span className="text-amber-400">{s.commandsRun}</span>
                      ) : (
                        <span className="text-zinc-700">—</span>
                      )}
                    </td>

                    <td className="px-3 py-2 whitespace-nowrap">
                      {s.testsPassed > 0 && (
                        <span className="text-green-400 mr-1">✓{s.testsPassed}</span>
                      )}
                      {s.testsFailed > 0 && (
                        <span className="text-red-400">✗{s.testsFailed}</span>
                      )}
                      {s.testsPassed === 0 && s.testsFailed === 0 && (
                        <span className="text-zinc-700">—</span>
                      )}
                    </td>

                    <td className="px-3 py-2 whitespace-nowrap">
                      {s.riskCount > 0 && s.maxSeverity ? (
                        <span className="flex items-center gap-1">
                          <SeverityChip severity={s.maxSeverity as Severity} />
                          <span className="text-zinc-500">×{s.riskCount}</span>
                        </span>
                      ) : (
                        <span className="text-zinc-700">—</span>
                      )}
                    </td>

                    <td className="px-3 py-2 whitespace-nowrap">
                      <StatusDot status={s.status} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
