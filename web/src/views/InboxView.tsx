import { AlertTriangle, CheckCircle2, RefreshCw, ShieldAlert, XCircle } from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import type { Approval, Run, ServiceStatus, TaskItem } from '../types';

interface InboxViewProps {
  approvals: Approval[];
  runs: Run[];
  tasks: TaskItem[];
  services: ServiceStatus[];
  readOnly: boolean;
  onRefresh: () => void;
  onSelectRun: (runId: string) => void;
}

export function InboxView({
  approvals,
  runs,
  tasks,
  services,
  readOnly,
  onRefresh,
  onSelectRun,
}: InboxViewProps) {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState('');

  const pendingApprovals = approvals.filter((a) => a.status === 'pending');
  const rateLimitedRuns = runs.filter((r) => r.state === 'rate_limited_all');
  const flaggedTasks = tasks.filter(
    (t) => t.lease_mode === 'stale' || t.labels.includes('scope-drift'),
  );
  const degradedServices = services.filter((s) => s.status === 'degraded');

  const resolve = async (id: string, decision: 'approved' | 'denied') => {
    setBusyId(id);
    setError('');
    try {
      await api.resolveApproval(id, decision);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to resolve approval');
    } finally {
      setBusyId(null);
    }
  };

  const totalAttention =
    pendingApprovals.length +
    rateLimitedRuns.length +
    flaggedTasks.length +
    degradedServices.length;

  return (
    <div className="space-y-5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-lg font-semibold tracking-tight">Triage Inbox</h1>
          <p className="text-xs text-slate-400">
            Attention-first queue for blocked approvals, dual rate limits, scope drift, and degraded services.
          </p>
        </div>
        <span className="shrink-0 whitespace-nowrap rounded-full border border-[#2c3547] bg-[#181d28] px-3 py-1 text-xs font-medium text-slate-300">
          {totalAttention} needing action
        </span>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-200">
          {error}
        </div>
      )}

      {totalAttention === 0 && (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-[#242b3a] bg-[#12161f] px-6 py-12 text-center">
          <CheckCircle2 className="mb-3 h-8 w-8 text-emerald-400" />
          <p className="text-sm font-medium text-slate-100">All clear — factory running smoothly</p>
          <p className="mt-1 text-xs text-slate-400">
            No blocked commands, dual rate-limit pauses, or degraded preview stacks right now.
          </p>
        </div>
      )}

      {pendingApprovals.map((ap) => {
        const run = runs.find((r) => r.id === ap.run_id);
        return (
          <div
            key={ap.id}
            className="rounded-2xl border border-amber-500/35 bg-[#12161f] p-4 shadow-lg"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <ShieldAlert className="h-4 w-4 text-amber-400" />
                <span className="text-xs font-semibold uppercase tracking-wider text-amber-300">
                  Approval Needed · {ap.kind}
                </span>
              </div>
              {run && (
                <button
                  type="button"
                  onClick={() => onSelectRun(run.id)}
                  className="font-mono-code text-xs text-indigo-300 hover:underline"
                >
                  {run.repo} · {run.branch}
                </button>
              )}
            </div>

            <h2 className="mt-2 text-sm font-semibold text-white">{ap.summary}</h2>

            {ap.command_preview && (
              <pre className="font-mono-code mt-2.5 overflow-x-auto rounded-lg border border-[#242b3a] bg-[#090b10] p-2.5 text-xs text-amber-200">
                $ {ap.command_preview}
              </pre>
            )}

            {ap.diff_stat && (
              <pre className="font-mono-code mt-2 overflow-x-auto rounded-lg border border-[#242b3a] bg-[#0b0d11] p-2.5 text-[11px] text-slate-300">
                {ap.diff_stat}
              </pre>
            )}

            {!readOnly && (
              <div className="mt-3.5 grid grid-cols-2 gap-2 sm:flex sm:justify-end">
                <button
                  type="button"
                  disabled={busyId === ap.id}
                  onClick={() => resolve(ap.id, 'denied')}
                  className="flex items-center justify-center gap-1.5 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-2.5 text-xs font-semibold text-rose-200 hover:bg-rose-500/20 disabled:opacity-50"
                >
                  <XCircle className="h-4 w-4" />
                  Deny
                </button>
                <button
                  type="button"
                  disabled={busyId === ap.id}
                  onClick={() => resolve(ap.id, 'approved')}
                  className="flex items-center justify-center gap-1.5 rounded-xl bg-emerald-500 px-4 py-2.5 text-xs font-semibold text-slate-950 hover:bg-emerald-400 disabled:opacity-50"
                >
                  <CheckCircle2 className="h-4 w-4" />
                  Approve & Resume
                </button>
              </div>
            )}
          </div>
        );
      })}

      {rateLimitedRuns.map((run) => (
        <div
          key={run.id}
          className="rounded-2xl border border-rose-500/40 bg-[#12161f] p-4"
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-rose-300">
              <RefreshCw className="h-4 w-4" />
              <span className="text-xs font-semibold uppercase tracking-wider">
                Circuit Breaker · Both Subscriptions Rate-Limited
              </span>
            </div>
            <button
              type="button"
              onClick={() => onSelectRun(run.id)}
              className="rounded-lg border border-[#2c3547] px-2.5 py-1 text-xs text-indigo-300 hover:bg-[#1a202d]"
            >
              Inspect Run
            </button>
          </div>
          <p className="mt-1.5 text-sm font-medium text-white">{run.title}</p>
          <p className="mt-0.5 text-xs text-slate-400">
            Task lease is safely paused in approval_hold; WIP checkpoint preserved on {run.branch}.
          </p>
        </div>
      ))}

      {flaggedTasks.map((tk) => (
        <div
          key={tk.id}
          className="rounded-2xl border border-amber-500/30 bg-[#12161f] p-4"
        >
          <div className="flex items-center gap-2 text-amber-300">
            <AlertTriangle className="h-4 w-4" />
            <span className="text-xs font-semibold uppercase tracking-wider">
              {tk.labels.includes('scope-drift') ? 'Scope Drift Detected' : 'Stale Task Lease'} · {tk.id}
            </span>
          </div>
          <p className="mt-1 text-sm font-medium text-white">{tk.title}</p>
          <p className="mt-0.5 text-xs text-slate-400">
            Owner: {tk.claimed_by_login || 'unassigned'} · Branch: {tk.branch || 'none'}
          </p>
        </div>
      ))}

      {degradedServices.map((svc) => (
        <div
          key={svc.id}
          className="rounded-2xl border border-rose-500/30 bg-[#12161f] p-4"
        >
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-rose-300">
              Degraded {svc.kind} Service
            </span>
            <span className="font-mono-code text-xs text-slate-400">{svc.compose_project}</span>
          </div>
          <p className="mt-1 text-sm font-medium text-white">{svc.name}</p>
        </div>
      ))}
    </div>
  );
}
