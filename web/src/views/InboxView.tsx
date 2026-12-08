import { AlertTriangle, Check, CheckCircle2, RefreshCw, ShieldAlert, X } from 'lucide-react';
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
  onSelectTask: (taskId: string) => void;
}

export function InboxView({
  approvals,
  runs,
  tasks,
  services,
  readOnly,
  onRefresh,
  onSelectRun,
  onSelectTask,
}: InboxViewProps) {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [notes, setNotes] = useState<Record<string, string>>({});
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
      await api.resolveApproval(id, decision, notes[id] ?? '');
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
      <div className="flex items-end justify-between gap-3 border-b border-[#e5e3dc] pb-4">
        <div className="min-w-0">
          <h1 className="text-xl font-semibold tracking-[-0.03em] text-[#111110]">Triage Inbox</h1>
          <p className="mt-0.5 text-xs text-[#57554e]">
            Human-in-the-loop gates requiring a decision before agents proceed.
          </p>
        </div>
        <span className="tabular-nums shrink-0 whitespace-nowrap rounded-md border border-[#e5e3dc] bg-white px-2.5 py-1 text-xs font-medium text-[#57554e]">
          {totalAttention} needing action
        </span>
      </div>

      {error && (
        <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] p-3 text-xs text-[#b91c1c]">
          {error}
        </div>
      )}

      {totalAttention === 0 && (
        <div className="bg-paper-dots flex flex-col items-center justify-center rounded-xl border border-[#e5e3dc] bg-white px-6 py-14 text-center">
          <div className="mb-3 flex h-9 w-9 items-center justify-center rounded-full border border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]">
            <CheckCircle2 className="h-5 w-5" />
          </div>
          <p className="text-sm font-semibold text-[#111110]">All clear — factory running smoothly</p>
          <p className="mt-1 max-w-sm text-xs text-[#57554e]">
            No blocked approvals, dual rate-limit pauses, scope drift warnings, or degraded services.
          </p>
        </div>
      )}

      {pendingApprovals.map((ap) => {
        const run = runs.find((r) => r.id === ap.run_id);
        return (
          <article
            key={ap.id}
            className="overflow-hidden rounded-xl border border-[#d4d1c7] bg-white shadow-[0_1px_2px_rgba(17,17,16,0.04)]"
          >
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[#e5e3dc] bg-[#faf9f6] px-4 py-2.5">
              <div className="flex items-center gap-2">
                <ShieldAlert className="h-3.5 w-3.5 text-[#d9481e]" />
                <span className="font-mono-code text-[11px] font-semibold uppercase tracking-wider text-[#111110]">
                  Approval · {ap.kind.replace('_', ' ')}
                </span>
              </div>
              {run && (
                <button
                  type="button"
                  onClick={() => onSelectRun(run.id)}
                  className="font-mono-code text-xs text-[#57554e] hover:text-[#111110] hover:underline"
                >
                  {run.repo} @ {run.branch}
                </button>
              )}
            </div>

            <div className="p-4">
              <h2 className="text-[15px] font-semibold tracking-[-0.015em] text-[#111110]">
                {ap.summary}
              </h2>

              {ap.command_preview && (
                <pre className="font-mono-code mt-3 overflow-x-auto rounded-lg bg-[#141413] p-3 text-xs text-[#f2f1ec]">
                  <span className="text-[#d9481e]">$</span> {ap.command_preview}
                </pre>
              )}

              {ap.diff_stat && (
                <pre className="font-mono-code mt-2.5 overflow-x-auto rounded-lg border border-[#e5e3dc] bg-[#faf9f6] p-3 text-[11px] text-[#57554e]">
                  {ap.diff_stat}
                </pre>
              )}

              {!readOnly && (
                <div className="mt-4 flex flex-col gap-2.5 border-t border-[#e5e3dc] pt-3.5 sm:flex-row sm:items-center">
                  <input
                    value={notes[ap.id] ?? ''}
                    onChange={(e) => setNotes((prev) => ({ ...prev, [ap.id]: e.target.value }))}
                    placeholder="Optional steering note for agent..."
                    className="flex-1 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={busyId === ap.id}
                      onClick={() => resolve(ap.id, 'denied')}
                      className="inline-flex min-h-[40px] shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-3.5 py-2 text-xs font-medium text-[#b91c1c] hover:border-[#fecaca] hover:bg-[#fef2f2] disabled:opacity-50 sm:min-h-0"
                    >
                      <X className="h-3.5 w-3.5" />
                      Deny
                    </button>
                    <button
                      type="button"
                      disabled={busyId === ap.id}
                      onClick={() => resolve(ap.id, 'approved')}
                      className="inline-flex min-h-[40px] flex-1 items-center justify-center gap-1.5 whitespace-nowrap rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0 sm:flex-none"
                    >
                      <Check className="h-3.5 w-3.5" />
                      Approve & Resume
                    </button>
                  </div>
                </div>
              )}
            </div>
          </article>
        );
      })}

      {rateLimitedRuns.map((run) => (
        <div
          key={run.id}
          className="rounded-xl border border-[#fecaca] bg-white p-4"
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-[#b91c1c]">
              <RefreshCw className="h-4 w-4" />
              <span className="font-mono-code text-[11px] font-semibold uppercase tracking-wider">
                Circuit Breaker · Both Subscriptions Rate-Limited
              </span>
            </div>
            <button
              type="button"
              onClick={() => onSelectRun(run.id)}
              className="rounded-md border border-[#d4d1c7] px-2.5 py-1 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec]"
            >
              Inspect Run
            </button>
          </div>
          <p className="mt-1.5 text-sm font-semibold text-[#111110]">{run.title}</p>
          <p className="mt-0.5 text-xs text-[#57554e]">
            Task lease paused safely in approval_hold; WIP checkpoint preserved on{' '}
            <span className="font-mono-code">{run.branch}</span>.
          </p>
        </div>
      ))}

      {flaggedTasks.map((tk) => (
        <div
          key={tk.id}
          className="flex items-center justify-between gap-3 rounded-xl border border-[#fde68a] bg-white p-4"
        >
          <div>
            <div className="flex items-center gap-2 text-[#9a4d09]">
              <AlertTriangle className="h-4 w-4" />
              <span className="font-mono-code text-[11px] font-semibold uppercase tracking-wider">
                {tk.labels.includes('scope-drift') ? 'Scope Drift' : 'Stale Task Lease'} · {tk.id}
              </span>
            </div>
            <p className="mt-1 text-sm font-medium text-[#111110]">{tk.title}</p>
          </div>
          <button
            type="button"
            onClick={() => onSelectTask(tk.id)}
            className="shrink-0 rounded-md border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec]"
          >
            Inspect
          </button>
        </div>
      ))}

      {degradedServices.map((svc) => (
        <div
          key={svc.id}
          className="rounded-xl border border-[#fecaca] bg-white p-4"
        >
          <div className="flex items-center justify-between">
            <span className="font-mono-code text-[11px] font-semibold uppercase tracking-wider text-[#b91c1c]">
              Degraded {svc.kind} Service
            </span>
            <span className="font-mono-code text-xs text-[#8a877f]">{svc.compose_project}</span>
          </div>
          <p className="mt-1 text-sm font-semibold text-[#111110]">{svc.name}</p>
        </div>
      ))}
    </div>
  );
}
