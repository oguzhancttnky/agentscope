import { useState } from "react";
import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { fetchCommands, fetchCommandOutput } from "../api/client";
import { SessionTabs } from "../components/SessionTabs";
import type { CommandRun } from "../types";

export function CommandOutput() {
  const { id } = useParams<{ id: string }>();
  const [selected, setSelected] = useState<CommandRun | null>(null);
  const [stream, setStream] = useState<"stdout" | "stderr">("stdout");

  const { data } = useQuery({
    queryKey: ["commands", id],
    queryFn: () => fetchCommands(id!),
    refetchInterval: 5000,
  });

  const { data: output, isLoading: outputLoading } = useQuery({
    queryKey: ["output", id, selected?.eventSeq, stream],
    queryFn: () => fetchCommandOutput(id!, selected!.eventSeq, stream),
    enabled: !!selected,
  });

  const commands = data?.commands ?? [];

  function exitCodeColor(code?: number) {
    if (code == null) return "text-zinc-500";
    if (code === 0) return "text-green-400";
    return "text-red-400";
  }

  return (
    <div>
      <SessionTabs />
      <div className="flex gap-4" style={{ minHeight: "70vh" }}>
        {/* Command list */}
        <div className="w-80 shrink-0 border border-zinc-800 rounded overflow-hidden">
          <div className="px-3 py-2 border-b border-zinc-800 text-zinc-500 text-xs">
            {commands.length} commands
          </div>
          <div className="overflow-y-auto max-h-[65vh]">
            {commands.length === 0 && (
              <div className="text-zinc-600 text-xs p-4 text-center">No commands.</div>
            )}
            {commands.map((c) => (
              <button
                key={c.eventSeq}
                onClick={() => setSelected(c)}
                className={`w-full text-left px-3 py-2 border-b border-zinc-800/50 hover:bg-zinc-900 text-xs ${
                  selected?.eventSeq === c.eventSeq ? "bg-zinc-900 border-l-2 border-blue-500" : ""
                }`}
              >
                <div className="text-zinc-200 truncate font-mono mb-0.5">{c.command}</div>
                <div className="flex gap-2 text-zinc-500">
                  <span className={exitCodeColor(c.exitCode)}>
                    exit {c.exitCode ?? "…"}
                  </span>
                  {c.durationMs != null && (
                    <span>{c.durationMs}ms</span>
                  )}
                  {c.testResult && c.testResult !== "none" && (
                    <span className={c.testResult === "passed" ? "text-green-400" : "text-red-400"}>
                      {c.testResult === "passed" ? "✓ test" : "✗ test"}
                    </span>
                  )}
                </div>
                <div className="text-zinc-700">{new Date(c.ts).toLocaleTimeString()}</div>
              </button>
            ))}
          </div>
        </div>

        {/* Output viewer */}
        <div className="flex-1 border border-zinc-800 rounded overflow-hidden flex flex-col">
          {!selected ? (
            <div className="text-zinc-600 text-sm p-8 text-center">
              Select a command to view output.
            </div>
          ) : (
            <>
              <div className="px-4 py-2 border-b border-zinc-800 bg-zinc-900 flex items-center gap-3">
                <span className="text-xs text-zinc-300 truncate flex-1">{selected.command}</span>
                <span className={`text-xs font-bold ${exitCodeColor(selected.exitCode)}`}>
                  exit {selected.exitCode}
                </span>
                <div className="flex gap-1">
                  {(["stdout", "stderr"] as const).map((s) => (
                    <button
                      key={s}
                      onClick={() => setStream(s)}
                      className={`px-2 py-0.5 text-xs rounded border ${
                        stream === s
                          ? "border-blue-500 text-blue-400"
                          : "border-zinc-700 text-zinc-500 hover:text-zinc-300"
                      }`}
                    >
                      {s}
                    </button>
                  ))}
                </div>
              </div>
              <div className="overflow-auto flex-1 p-3">
                {outputLoading ? (
                  <div className="text-zinc-600 text-xs">Loading…</div>
                ) : output?.content ? (
                  <pre className="text-xs text-zinc-300 whitespace-pre-wrap">
                    {output.content}
                  </pre>
                ) : (
                  <div className="text-zinc-600 text-xs">No {stream} output.</div>
                )}
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
