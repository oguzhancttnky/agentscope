import type { Severity } from "../types";

const colors: Record<Severity, string> = {
  low: "bg-zinc-700 text-zinc-300",
  medium: "bg-yellow-900/60 text-yellow-300 border border-yellow-700",
  high: "bg-orange-900/60 text-orange-300 border border-orange-700",
  critical: "bg-red-900/60 text-red-300 border border-red-700 font-bold",
};

export function SeverityChip({ severity }: { severity: Severity }) {
  return (
    <span className={`px-1.5 py-0.5 rounded text-xs ${colors[severity]}`}>
      {severity}
    </span>
  );
}
