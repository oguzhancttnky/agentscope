import { useEffect, useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { fetchSession, fetchEvents, createSSEStream } from "../api/client";
import { EventItem } from "../components/EventItem";
import { SessionTabs } from "../components/SessionTabs";
import type { Event as AgentEvent } from "../types";
type Event = AgentEvent;

const EVENT_TYPES = [
  "All", "UserPromptSubmitted", "AgentThinking", "FileRead", "FileChanged",
  "CommandStarted", "CommandFinished", "TestPassed", "TestFailed", "RiskDetected",
];

export function SessionDetail() {
  const { id } = useParams<{ id: string }>();
  const [events, setEvents] = useState<Event[]>([]);
  const [filter, setFilter] = useState("All");
  const [pinToBottom, setPinToBottom] = useState(true);
  const bottomRef = useRef<HTMLDivElement>(null);

  const { data: session } = useQuery({
    queryKey: ["session", id],
    queryFn: () => fetchSession(id!),
    refetchInterval: 5000,
  });

  // Load initial events.
  useQuery({
    queryKey: ["events", id],
    queryFn: async () => {
      const res = await fetchEvents(id!, { limit: 500 });
      setEvents(res.events ?? []);
      return res;
    },
    enabled: !!id,
  });

  // SSE live stream.
  useEffect(() => {
    if (!id || session?.status !== "live") return;
    const lastSeq = events.length > 0 ? events[events.length - 1].sessionSeq : 0;
    const es = createSSEStream(id, lastSeq, (ev) => {
      setEvents((prev) => [...prev, ev]);
    });
    return () => es.close();
  }, [id, session?.status]);

  // Pin to bottom.
  useEffect(() => {
    if (pinToBottom && bottomRef.current) {
      bottomRef.current.scrollIntoView({ behavior: "smooth" });
    }
  }, [events, pinToBottom]);

  const filtered = filter === "All" ? events : events.filter((e) => e.eventType === filter);

  return (
    <div>
      <SessionTabs />

      <div className="flex items-center gap-3 mb-3">
        <span className="text-zinc-500 text-xs">{session?.cwd ?? ""}</span>
        {session?.status === "live" && (
          <span className="flex items-center gap-1 text-green-400 text-xs">
            <span className="w-1.5 h-1.5 rounded-full bg-green-400 animate-pulse" />
            live
          </span>
        )}
        <span className="text-zinc-700 text-xs ml-auto">{events.length} events</span>
      </div>

      {/* Filter chips */}
      <div className="flex gap-1 flex-wrap mb-3">
        {EVENT_TYPES.map((t) => (
          <button
            key={t}
            onClick={() => setFilter(t)}
            className={`px-2 py-0.5 text-xs rounded border ${
              filter === t
                ? "border-blue-500 text-blue-400"
                : "border-zinc-800 text-zinc-500 hover:text-zinc-300"
            }`}
          >
            {t}
          </button>
        ))}
        <button
          onClick={() => setPinToBottom((p) => !p)}
          className={`ml-auto px-2 py-0.5 text-xs rounded border ${
            pinToBottom ? "border-green-600 text-green-400" : "border-zinc-800 text-zinc-500"
          }`}
        >
          {pinToBottom ? "↓ pinned" : "↓ pin"}
        </button>
      </div>

      {/* Event stream */}
      <div className="border border-zinc-800 rounded overflow-hidden bg-zinc-950">
        <div className="max-h-[70vh] overflow-y-auto">
          {filtered.length === 0 && (
            <div className="text-zinc-600 text-sm p-8 text-center">No events yet.</div>
          )}
          {filtered.map((ev) => (
            <EventItem
              key={ev.seq}
              event={ev}
              highlight={ev.eventType === "RiskDetected"}
            />
          ))}
          <div ref={bottomRef} />
        </div>
      </div>
    </div>
  );
}
