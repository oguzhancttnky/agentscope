import { useState, useMemo, useRef, useEffect } from "react";
import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { fetchEvents, fetchDiff } from "../api/client";
import { SessionTabs } from "../components/SessionTabs";
import type { Event as AgentEvent } from "../types";
type Event = AgentEvent;

// ── Turn grouping ──────────────────────────────────────────────────────────

interface Turn {
  idx: number;
  prompt: Event | null;
  thinking: Event[];
  actions: Event[];
  firstSeq: number;
  lastSeq: number;
}

function groupIntoTurns(events: Event[]): Turn[] {
  const turns: Turn[] = [];
  let current: Turn = { idx: 0, prompt: null, thinking: [], actions: [], firstSeq: 0, lastSeq: 0 };

  for (const ev of events) {
    if (ev.eventType === "UserPromptSubmitted") {
      if (current.prompt || current.actions.length > 0 || current.thinking.length > 0) {
        const lastAction = current.actions[current.actions.length - 1];
        const lastThink = current.thinking[current.thinking.length - 1];
        current.lastSeq = lastAction?.sessionSeq ?? lastThink?.sessionSeq ?? current.prompt?.sessionSeq ?? 0;
        turns.push(current);
        current = { idx: turns.length, prompt: null, thinking: [], actions: [], firstSeq: ev.sessionSeq, lastSeq: ev.sessionSeq };
      } else {
        current.firstSeq = ev.sessionSeq;
      }
      current.prompt = ev;
    } else if (ev.eventType === "AgentThinking") {
      if (current.firstSeq === 0) current.firstSeq = ev.sessionSeq;
      current.thinking.push(ev);
    } else if (ev.eventType !== "SessionStarted") {
      if (current.firstSeq === 0) current.firstSeq = ev.sessionSeq;
      current.actions.push(ev);
    }
  }
  if (current.prompt || current.actions.length > 0 || current.thinking.length > 0) {
    const lastAction = current.actions[current.actions.length - 1];
    const lastThink = current.thinking[current.thinking.length - 1];
    current.lastSeq = lastAction?.sessionSeq ?? lastThink?.sessionSeq ?? current.prompt?.sessionSeq ?? 0;
    turns.push(current);
  }
  return turns;
}

// ── Diff viewer ────────────────────────────────────────────────────────────

function FileDiffBlock({ sessionId, eventSeq, path }: { sessionId: string; eventSeq: number; path: string }) {
  const [open, setOpen] = useState(false);
  const { data, isLoading } = useQuery({
    queryKey: ["diff", sessionId, eventSeq],
    queryFn: () => fetchDiff(sessionId, eventSeq),
    enabled: open,
  });

  const lines = useMemo(() => {
    if (!data) return null;
    const before = (data.before ?? "").split("\n");
    const after = (data.after ?? "").split("\n");
    if (data.before === data.after) return null; // no diff
    // Simple unified-style diff: mark added/removed lines
    const result: { t: "add" | "del" | "ctx"; s: string }[] = [];
    const maxLen = Math.max(before.length, after.length);
    for (let i = 0; i < maxLen; i++) {
      const b = before[i];
      const a = after[i];
      if (b === a) { result.push({ t: "ctx", s: b ?? "" }); continue; }
      if (b !== undefined) result.push({ t: "del", s: b });
      if (a !== undefined) result.push({ t: "add", s: a });
    }
    return result;
  }, [data]);

  return (
    <div className="mt-1">
      <button
        onClick={() => setOpen((p) => !p)}
        className="flex items-center gap-2 text-xs text-cyan-400 hover:text-cyan-300"
      >
        <span>✏️</span>
        <span className="font-mono">{path}</span>
        <span className="text-zinc-600">{open ? "▲" : "▼ view diff"}</span>
      </button>
      {open && (
        <div className="mt-1 ml-4 rounded border border-zinc-800 overflow-hidden">
          {isLoading && <div className="text-xs text-zinc-600 p-2">Loading diff…</div>}
          {lines && lines.length > 0 ? (
            <div className="max-h-64 overflow-y-auto font-mono text-xs leading-relaxed">
              {lines.map((l, i) => (
                <div
                  key={i}
                  className={
                    l.t === "add"
                      ? "bg-green-950/60 text-green-300 px-2"
                      : l.t === "del"
                      ? "bg-red-950/60 text-red-300 px-2"
                      : "text-zinc-600 px-2"
                  }
                >
                  {l.t === "add" ? "+ " : l.t === "del" ? "- " : "  "}
                  {l.s}
                </div>
              ))}
            </div>
          ) : (
            !isLoading && <div className="text-xs text-zinc-600 p-2">No text diff available (binary or identical).</div>
          )}
        </div>
      )}
    </div>
  );
}

// ── Action rendering ───────────────────────────────────────────────────────

function ActionLine({ ev, sessionId }: { ev: Event; sessionId: string }) {
  const p = ev.payload;

  switch (ev.eventType) {
    case "FileRead":
      return (
        <div className="flex gap-2 text-xs py-0.5">
          <span className="text-zinc-600 shrink-0">👁</span>
          <span className="text-zinc-500 font-mono truncate">{String(p.path ?? "")}</span>
        </div>
      );

    case "FileChanged":
      return (
        <div className="py-0.5">
          <FileDiffBlock sessionId={sessionId} eventSeq={ev.sessionSeq} path={String(p.path ?? "")} />
        </div>
      );

    case "CommandStarted":
      return (
        <div className="flex gap-2 text-xs py-0.5">
          <span className="text-amber-600 shrink-0">▷</span>
          <span className="text-amber-300/70 font-mono truncate">{String(p.command ?? "").slice(0, 120)}</span>
        </div>
      );

    case "CommandFinished": {
      const exit = p.exitCode as number ?? 0;
      const cmd = String(p.command ?? "").slice(0, 100);
      const dur = p.durationMs ? `${Math.round((p.durationMs as number) / 1000)}s` : "";
      return (
        <div className="flex gap-2 text-xs py-0.5">
          <span className={exit === 0 ? "text-green-500 shrink-0" : "text-red-500 shrink-0"}>
            {exit === 0 ? "✓" : "✗"}
          </span>
          <span className="text-zinc-400 font-mono truncate">{cmd}</span>
          {dur && <span className="text-zinc-600 shrink-0">{dur}</span>}
          <span className={`shrink-0 ${exit === 0 ? "text-green-600" : "text-red-400"}`}>
            exit {exit}
          </span>
        </div>
      );
    }

    case "RiskDetected":
      return (
        <div className="flex gap-2 text-xs py-0.5 bg-orange-950/30 rounded px-1">
          <span className="text-orange-400 shrink-0">⚠</span>
          <span className="text-orange-300">[{String(p.ruleId ?? "")}]</span>
          <span className="text-orange-200/70 truncate">{String(p.message ?? "")}</span>
        </div>
      );

    case "TestPassed":
      return (
        <div className="flex gap-2 text-xs py-0.5">
          <span className="text-green-500 shrink-0">✅</span>
          <span className="text-green-400/70 truncate">{String(p.command ?? p.summary ?? "tests passed")}</span>
        </div>
      );

    case "TestFailed":
      return (
        <div className="flex gap-2 text-xs py-0.5">
          <span className="text-red-500 shrink-0">❌</span>
          <span className="text-red-400/70 truncate">{String(p.command ?? p.summary ?? "tests failed")}</span>
        </div>
      );

    case "SessionFinished":
      return (
        <div className="flex gap-2 text-xs py-0.5 text-blue-400">
          <span>■</span>
          <span>Session ended</span>
        </div>
      );

    case "ToolCallStarted": {
      const tool = String(p.toolName ?? "");
      if (["Read", "Write", "Edit", "MultiEdit", "Bash", "Shell", "Run"].includes(tool)) return null;
      return (
        <div className="flex gap-2 text-xs py-0.5">
          <span className="text-zinc-600 shrink-0">⚡</span>
          <span className="text-zinc-500 font-mono">{tool}</span>
        </div>
      );
    }

    default:
      return null;
  }
}

// ── Turn card ──────────────────────────────────────────────────────────────

function TurnCard({
  turn,
  sessionId,
  isActive,
  isCurrent,
  onClick,
}: {
  turn: Turn;
  sessionId: string;
  isActive: boolean;
  isCurrent: boolean;
  onClick: () => void;
}) {
  const [thinkOpen, setThinkOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (isCurrent && ref.current) {
      ref.current.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  }, [isCurrent]);

  const promptText = turn.prompt ? String(turn.prompt.payload.prompt ?? "") : "";
  const thinkingText = turn.thinking.map((t) => String(t.payload.thinking ?? "")).join("\n\n");

  return (
    <div
      ref={ref}
      onClick={onClick}
      className={`rounded border mb-2 cursor-pointer transition-colors ${
        isCurrent
          ? "border-blue-600 bg-blue-950/20"
          : isActive
          ? "border-zinc-700 bg-zinc-900/50 hover:border-zinc-600"
          : "border-zinc-800/50 bg-zinc-950/50 hover:border-zinc-700 opacity-60"
      }`}
    >
      {/* Turn header */}
      <div className="px-3 py-2 border-b border-zinc-800/50">
        <div className="flex items-start gap-2">
          <span className="text-violet-400 text-xs shrink-0 mt-0.5">💬</span>
          <p className="text-xs text-zinc-200 leading-relaxed line-clamp-3">
            {promptText || <span className="text-zinc-600 italic">— system / no prompt —</span>}
          </p>
        </div>
      </div>

      {/* Thinking block */}
      {thinkingText && (
        <div className="border-b border-zinc-800/50">
          <button
            onClick={(e) => { e.stopPropagation(); setThinkOpen((p) => !p); }}
            className="w-full flex items-center gap-2 px-3 py-1.5 text-xs text-indigo-400 hover:text-indigo-300 text-left"
          >
            <span>🧠</span>
            <span>Thinking ({turn.thinking.length} block{turn.thinking.length !== 1 ? "s" : ""})</span>
            <span className="ml-auto text-zinc-600">{thinkOpen ? "▲" : "▼"}</span>
          </button>
          {thinkOpen && (
            <div className="px-3 pb-2">
              <div className="text-xs text-indigo-300/80 bg-indigo-950/40 border border-indigo-900/40 rounded p-2 whitespace-pre-wrap font-mono leading-relaxed max-h-80 overflow-y-auto">
                {thinkingText}
              </div>
            </div>
          )}
        </div>
      )}

      {/* Actions */}
      {turn.actions.length > 0 && (
        <div className="px-3 py-2 space-y-0.5">
          {turn.actions.map((ev) => (
            <ActionLine key={ev.seq} ev={ev} sessionId={sessionId} />
          ))}
        </div>
      )}
    </div>
  );
}

// ── Main page ──────────────────────────────────────────────────────────────

export function Replay() {
  const { id } = useParams<{ id: string }>();
  const [cursor, setCursor] = useState(0);

  const { data, isLoading } = useQuery({
    queryKey: ["events-all", id],
    queryFn: () => fetchEvents(id!, { limit: 1000 }),
    enabled: !!id,
  });

  const events = data?.events ?? [];
  const turns = useMemo(() => groupIntoTurns(events), [events]);
  const max = turns.length;

  // Which turn contains the cursor event?
  const activeTurnIdx = useMemo(() => {
    if (turns.length === 0) return 0;
    const cursorSeq = events[cursor]?.sessionSeq ?? 0;
    for (let i = turns.length - 1; i >= 0; i--) {
      if (turns[i].firstSeq <= cursorSeq) return i;
    }
    return 0;
  }, [cursor, turns, events]);

  // Stats up to cursor
  const visible = events.slice(0, cursor + 1);
  const filesChanged = visible.filter((e) => e.eventType === "FileChanged").length;
  const commandsRun = visible.filter((e) => e.eventType === "CommandFinished").length;
  const risksFound = visible.filter((e) => e.eventType === "RiskDetected").length;
  const lastFail = [...visible].reverse().find((e) => e.eventType === "CommandFinished" && (e.payload.exitCode as number) !== 0);

  return (
    <div>
      <SessionTabs />

      {isLoading && <div className="text-zinc-500 text-xs">Loading events…</div>}
      {!isLoading && events.length === 0 && (
        <div className="text-zinc-600 text-sm p-8 text-center">No events to replay.</div>
      )}

      {events.length > 0 && (
        <>
          {/* Scrubber */}
          <div className="mb-4 border border-zinc-800 rounded p-3 bg-zinc-900">
            <div className="flex items-center gap-3 mb-2">
              <span className="text-xs text-zinc-500">Event</span>
              <span className="text-xs text-zinc-200 font-bold">{cursor + 1} / {events.length}</span>
              <span className="text-xs text-zinc-600">{events[cursor]?.eventType}</span>
              <span className="text-xs text-zinc-700 ml-1">
                {events[cursor] ? new Date(events[cursor].ts).toLocaleTimeString() : ""}
              </span>
            </div>
            <input
              type="range"
              min={0}
              max={events.length - 1}
              value={cursor}
              onChange={(e) => setCursor(Number(e.target.value))}
              className="w-full accent-blue-500"
            />
            <div className="flex justify-between text-xs text-zinc-700 mt-1">
              <button onClick={() => setCursor(0)} className="hover:text-zinc-400">⏮ start</button>
              <button onClick={() => setCursor((p) => Math.max(0, p - 1))} className="hover:text-zinc-400">← prev</button>
              <button onClick={() => setCursor((p) => Math.min(events.length - 1, p + 1))} className="hover:text-zinc-400">next →</button>
              <button onClick={() => setCursor(events.length - 1)} className="hover:text-zinc-400">end ⏭</button>
            </div>
          </div>

          {/* Stats bar */}
          <div className="grid grid-cols-4 gap-2 mb-4 text-xs">
            {[
              { label: "Turns", value: activeTurnIdx + 1, color: "text-blue-400" },
              { label: "Files", value: filesChanged, color: "text-cyan-400" },
              { label: "Commands", value: commandsRun, color: "text-amber-400" },
              { label: "Risks", value: risksFound, color: risksFound > 0 ? "text-orange-400" : "text-zinc-600" },
            ].map((s) => (
              <div key={s.label} className="border border-zinc-800 rounded p-2 bg-zinc-950">
                <div className="text-zinc-600 mb-0.5">{s.label}</div>
                <div className={`font-bold text-base ${s.color}`}>{s.value}</div>
              </div>
            ))}
          </div>

          {/* Last failure */}
          {lastFail && (
            <div className="mb-3 text-xs border border-red-900/40 bg-red-950/20 rounded p-2 text-red-400">
              Last failure: <span className="font-mono">{String(lastFail.payload.command ?? "").slice(0, 80)}</span>
              <span className="ml-2 text-red-600">exit {lastFail.payload.exitCode as number}</span>
            </div>
          )}

          {/* Narrative timeline */}
          <div className="max-h-[65vh] overflow-y-auto pr-1">
            {max === 0 ? (
              <div className="text-zinc-600 text-xs text-center py-8">No turns yet.</div>
            ) : (
              turns.map((turn, i) => (
                <TurnCard
                  key={turn.idx}
                  turn={turn}
                  sessionId={id!}
                  isActive={i <= activeTurnIdx}
                  isCurrent={i === activeTurnIdx}
                  onClick={() => {
                    // Jump cursor to first event of this turn
                    const targetSeq = turn.firstSeq;
                    const evIdx = events.findIndex((e) => e.sessionSeq >= targetSeq);
                    if (evIdx >= 0) setCursor(evIdx);
                  }}
                />
              ))
            )}
          </div>
        </>
      )}
    </div>
  );
}
