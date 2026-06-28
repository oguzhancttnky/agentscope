import { useState } from "react";
import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { fetchDiffs, fetchDiff } from "../api/client";
import { DiffViewer } from "../components/DiffViewer";
import { SessionTabs } from "../components/SessionTabs";
import type { FileChange } from "../types";

const changeColor: Record<string, string> = {
  create: "text-green-400",
  modify: "text-cyan-400",
  delete: "text-red-400",
};

export function DiffTimeline() {
  const { id } = useParams<{ id: string }>();
  const [selected, setSelected] = useState<FileChange | null>(null);
  const [pathFilter, setPathFilter] = useState("");

  const { data } = useQuery({
    queryKey: ["diffs", id],
    queryFn: () => fetchDiffs(id!),
    refetchInterval: 5000,
  });

  const { data: diff, isLoading: diffLoading } = useQuery({
    queryKey: ["diff", id, selected?.eventSeq],
    queryFn: () => fetchDiff(id!, selected!.eventSeq),
    enabled: !!selected,
  });

  const changes = data?.diffs ?? [];
  const filtered = pathFilter
    ? changes.filter((c) => c.path.includes(pathFilter))
    : changes;

  return (
    <div>
      <SessionTabs />
      <div className="flex gap-4" style={{ minHeight: "70vh" }}>
        {/* Left: file change list */}
        <div className="w-72 shrink-0 border border-zinc-800 rounded overflow-hidden">
          <div className="p-2 border-b border-zinc-800">
            <input
              placeholder="filter path…"
              value={pathFilter}
              onChange={(e) => setPathFilter(e.target.value)}
              className="w-full bg-zinc-900 border border-zinc-700 rounded px-2 py-1 text-xs text-zinc-300 placeholder-zinc-600"
            />
          </div>
          <div className="overflow-y-auto max-h-[65vh]">
            {filtered.length === 0 && (
              <div className="text-zinc-600 text-xs p-4 text-center">No file changes.</div>
            )}
            {filtered.map((c) => (
              <button
                key={`${c.eventSeq}-${c.path}`}
                onClick={() => setSelected(c)}
                className={`w-full text-left px-3 py-2 border-b border-zinc-800/50 hover:bg-zinc-900 text-xs ${
                  selected?.eventSeq === c.eventSeq ? "bg-zinc-900 border-l-2 border-blue-500" : ""
                }`}
              >
                <div className={`${changeColor[c.changeType]} font-bold mb-0.5`}>
                  [{c.changeType}]
                </div>
                <div className="text-zinc-300 truncate">{c.path}</div>
                <div className="text-zinc-600">
                  {new Date(c.ts).toLocaleTimeString()}
                </div>
              </button>
            ))}
          </div>
        </div>

        {/* Right: diff viewer */}
        <div className="flex-1 border border-zinc-800 rounded overflow-hidden">
          {!selected && (
            <div className="text-zinc-600 text-sm p-8 text-center">
              Select a file change to view the diff.
            </div>
          )}
          {selected && (
            <div>
              <div className="px-4 py-2 border-b border-zinc-800 bg-zinc-900 text-xs text-zinc-300">
                {selected.path}
                <span className={`ml-2 ${changeColor[selected.changeType]}`}>
                  [{selected.changeType}]
                </span>
              </div>
              <div className="overflow-auto max-h-[65vh] p-2">
                {diffLoading ? (
                  <div className="text-zinc-600 text-xs p-4">Loading…</div>
                ) : diff ? (
                  <DiffViewer
                    path={diff.path}
                    before={diff.before}
                    after={diff.after}
                  />
                ) : null}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
