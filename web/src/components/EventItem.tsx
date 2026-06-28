import { useState } from "react";
import type { Event as AgentEvent } from "../types";
type Event = AgentEvent;

const icons: Record<string, string> = {
  SessionStarted: "▶",
  UserPromptSubmitted: "💬",
  AgentThinking: "🧠",
  AgentMessage: "🤖",
  ToolCallStarted: "⚡",
  ToolCallFinished: "✓",
  FileRead: "👁",
  FileChanged: "✏️",
  CommandStarted: "▷",
  CommandFinished: "□",
  TestRunDetected: "🧪",
  TestPassed: "✅",
  TestFailed: "❌",
  PermissionRequested: "🔐",
  PermissionDenied: "🚫",
  RiskDetected: "⚠",
  SessionFinished: "■",
  ErrorOccurred: "💥",
};

const colorsByType: Record<string, string> = {
  SessionStarted: "text-blue-400",
  SessionFinished: "text-blue-400",
  UserPromptSubmitted: "text-violet-400",
  AgentThinking: "text-indigo-400",
  AgentMessage: "text-violet-300",
  FileRead: "text-zinc-400",
  FileChanged: "text-cyan-400",
  CommandStarted: "text-amber-400",
  CommandFinished: "text-amber-300",
  TestPassed: "text-green-400",
  TestFailed: "text-red-400",
  RiskDetected: "text-orange-400",
  PermissionDenied: "text-red-400",
  ErrorOccurred: "text-red-500",
};

function formatTime(ts: number) {
  return new Date(ts).toLocaleTimeString("en-US", {
    hour12: false,
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

function payloadSummary(ev: Event): string {
  const p = ev.payload;
  switch (ev.eventType) {
    case "UserPromptSubmitted":
      return String(p.prompt ?? "").slice(0, 120);
    case "AgentThinking":
      return String(p.thinking ?? "").slice(0, 120);
    case "AgentMessage":
      return String(p.text ?? "").slice(0, 120);
    case "FileRead":
      return String(p.path ?? "");
    case "FileChanged":
      return `[${p.changeType}] ${p.path}`;
    case "CommandStarted":
    case "CommandFinished":
      return String(p.command ?? "").slice(0, 120);
    case "ToolCallStarted":
      return `${p.toolName}(${JSON.stringify(p.toolInput ?? {}).slice(0, 80)})`;
    case "RiskDetected":
      return `[${p.ruleId}] ${p.message}`;
    case "TestPassed":
    case "TestFailed":
      return String(p.summary ?? p.command ?? "");
    default:
      return JSON.stringify(p).slice(0, 120);
  }
}

export function EventItem({ event, highlight }: { event: Event; highlight?: boolean }) {
  const [expanded, setExpanded] = useState(false);
  const isThinking = event.eventType === "AgentThinking";
  const icon = icons[event.eventType] ?? "·";
  const color = colorsByType[event.eventType] ?? "text-zinc-400";
  const summary = payloadSummary(event);

  return (
    <div
      className={`py-1 px-2 rounded group ${
        highlight ? "bg-orange-950/30 border-l-2 border-orange-500" : "hover:bg-zinc-900"
      }`}
    >
      <div
        className={`flex gap-3 ${isThinking ? "cursor-pointer" : ""}`}
        onClick={() => isThinking && setExpanded((p) => !p)}
      >
        <span className="text-zinc-600 text-xs w-20 shrink-0 pt-px">
          {formatTime(event.ts)}
        </span>
        <span className="w-4 shrink-0 text-center">{icon}</span>
        <span className={`text-xs w-36 shrink-0 ${color}`}>{event.eventType}</span>
        <span className="text-xs text-zinc-400 truncate flex-1">{summary}</span>
        {isThinking && (
          <span className="text-zinc-700 text-xs shrink-0">{expanded ? "▲" : "▼"}</span>
        )}
        <span className="text-zinc-700 text-xs shrink-0">#{event.sessionSeq}</span>
      </div>
      {isThinking && expanded && (
        <div className="ml-24 mt-1 mb-2 text-xs text-indigo-300/80 bg-indigo-950/30 border border-indigo-900/50 rounded p-2 whitespace-pre-wrap font-mono leading-relaxed max-h-64 overflow-y-auto">
          {String(event.payload.thinking ?? "")}
        </div>
      )}
    </div>
  );
}
