import { useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { fetchRisks } from "../api/client";
import { SeverityChip } from "../components/SeverityChip";
import { SessionTabs } from "../components/SessionTabs";
import type { Severity } from "../types";

const severityOrder: Record<Severity, number> = {
  critical: 0,
  high: 1,
  medium: 2,
  low: 3,
};

const ruleDescriptions: Record<string, string> = {
  "cmd.rm_rf": "Destructive removal command (rm -rf) executed",
  "cmd.sudo": "Privilege escalation via sudo",
  "cmd.chmod_777": "World-writable permissions set on a file",
  "cmd.curl_pipe_sh": "Remote code execution via curl/wget pipe to shell",
  "cmd.destructive_git": "Destructive git operation (force push, hard reset, branch -D)",
  "file.secret_access": "Sensitive file (credentials, keys, secrets) accessed or modified",
  "file.migration": "Database migration file modified",
  "file.lockfile": "Lock file modified (dependency changes)",
  "file.ci_config": "CI/CD configuration file modified",
  "file.container": "Container or orchestration file modified",
  "file.prod_config": "Production configuration file modified",
  "behav.file_thrash": "Same file modified many times — possible confusion or retry loop",
  "behav.test_thrash": "Same test command failed repeatedly — agent stuck in retry loop",
  "behav.scope_blowup": "Large number of files changed — scope may be broader than expected",
  "behav.finish_on_red": "Session ended while tests were still failing",
  "behav.no_tests_after_change": "Source files changed but no tests were run",
  "behav.silent_failure": "Agent continued after a non-zero exit code without apparent remediation",
};

export function RiskPanel() {
  const { id } = useParams<{ id: string }>();

  const { data, isLoading } = useQuery({
    queryKey: ["risks", id],
    queryFn: () => fetchRisks(id!),
    refetchInterval: 5000,
  });

  const findings = (data?.findings ?? []).sort(
    (a, b) => severityOrder[a.severity as Severity] - severityOrder[b.severity as Severity]
  );

  return (
    <div>
      <SessionTabs />
      {isLoading && <div className="text-zinc-500 text-xs">Loading…</div>}

      {!isLoading && findings.length === 0 && (
        <div className="border border-green-900/40 rounded p-8 text-center bg-green-950/10">
          <div className="text-green-400 text-2xl mb-2">✓</div>
          <div className="text-green-400 text-sm font-bold">No risks detected</div>
          <div className="text-green-700 text-xs mt-1">
            All 15 deterministic rules passed for this session.
          </div>
        </div>
      )}

      <div className="space-y-2">
        {findings.map((f) => (
          <div
            key={f.id}
            className={`border rounded p-3 ${
              f.severity === "critical"
                ? "border-red-800 bg-red-950/20"
                : f.severity === "high"
                ? "border-orange-800 bg-orange-950/20"
                : f.severity === "medium"
                ? "border-yellow-800 bg-yellow-950/10"
                : "border-zinc-800 bg-zinc-900/50"
            }`}
          >
            <div className="flex items-center gap-2 mb-1">
              <SeverityChip severity={f.severity as Severity} />
              <code className="text-xs text-zinc-400">{f.ruleId}</code>
            </div>
            <div className="text-sm text-zinc-200 mb-1">{f.message}</div>
            {ruleDescriptions[f.ruleId] && (
              <div className="text-xs text-zinc-500">{ruleDescriptions[f.ruleId]}</div>
            )}
            {f.ref && (
              <div className="mt-1 text-xs text-zinc-600 font-mono truncate">
                → {f.ref}
              </div>
            )}
            {f.eventSeq != null && (
              <div className="mt-1 text-xs text-zinc-700">event #{f.eventSeq}</div>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}
