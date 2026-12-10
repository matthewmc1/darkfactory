import { AlertTriangle, Check, CheckCircle2, RefreshCw, ShieldAlert, ShieldCheck, X } from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { OpenInHarnessPopover } from '../components/OpenInHarnessPopover';
import { PageHeader } from '../components/ui';
import type { Approval, ChangeUnit, HarnessCatalog, Run, ServiceStatus, TaskItem } from '../types';

interface InboxViewProps {
  approvals: Approval[];
  changes?: ChangeUnit[];
  runs: Run[];
  tasks: TaskItem[];
  services: ServiceStatus[];
  catalog?: HarnessCatalog | null;
  activeClient?: string;
  readOnly: boolean;
  onRefresh: () => void;
  onSelectRun: (runId: string) => void;
  onSelectTask: (taskId: string) => void;
  onOpenTrain?: () => void;
}

export function InboxView({
  approvals,
  changes = [],
  runs,
  tasks,
  services,
  catalog = null,
  activeClient = '',
  readOnly,
  onRefresh,
  onSelectRun,
  onSelectTask,
  onOpenTrain,
}: InboxViewProps) {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [error, setError] = useState('');

  const pendingApprovals = approvals.filter((a) => a.status === 'pending');
  const architectChanges = changes.filter((c) => c.train_state === 'needs_architect');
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

  const approveTier2 = async (ch: ChangeUnit) => {
    setBusyId(ch.id);
    setError('');
    try {
      await api.reviewChange(ch.id, { mode: 'architect_approve', note: notes[ch.id] ?? '' });
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to approve architectural gate');
    } finally {
      setBusyId(null);
    }
  };

  const totalAttention =
    pendingApprovals.length +
    architectChanges.length +
    rateLimitedRuns.length +
    flaggedTasks.length +
    degradedServices.length;

  return (
    <div className="space-y-5">
      <PageHeader
        eyebrow={activeClient ? `${activeClient} · Architectural & Command Oversight` : 'Human-in-the-Loop Oversight'}
        title="Triage Inbox"
        subtitle="High-risk Tier-2 architectural gates, command approvals, scope-drift alerts, and circuit breakers requiring explicit sign-off."
        actions={
          <span className="tabular-nums shrink-0 whitespace-nowrap rounded-md border border-[#e5e3dc] bg-white px-2.5 py-1 text-xs font-medium text-[#57554e]">
            {totalAttention} needing action
          </span>
        }
      />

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

      {architectChanges.map((ch) => (
        <article
          key={ch.id}
          className="overflow-visible rounded-xl border border-[#d4d1c7] bg-white shadow-[0_1px_2px_rgba(17,17,16,0.04)]"
        >
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-t-xl border-b border-[#e5e3dc] bg-[#faf9f6] px-4 py-2.5">
            <div className="flex items-center gap-2">
              <ShieldCheck className="h-3.5 w-3.5 text-[#d9481e]" />
              <span className="font-mono-code text-[11px] font-semibold uppercase tracking-wider text-[#111110]">
                Tier-2 Architectural Oversight · {ch.change_id}
              </span>
            </div>
            <div className="flex items-center gap-2">
              <span className="font-mono-code text-xs text-[#57554e]">{ch.repo_name}</span>
              <OpenInHarnessPopover
                compact
                label="Open in AGY"
                catalog={catalog}
                repo={ch.repo_name}
                taskId={ch.task_id}
                runId={ch.run_id}
                title={ch.title}
                promptBrief={ch.intent_summary}
              />
            </div>
          </div>
          <div className="p-4">
            <h2 className="text-[15px] font-semibold tracking-[-0.015em] text-[#111110]">{ch.title}</h2>
            <p className="mt-1 text-xs leading-relaxed text-[#57554e]">{ch.intent_summary}</p>
            {ch.risk_reasons.length > 0 && (
              <div className="mt-2 rounded-lg border border-[#fde68a] bg-[#fffbeb] px-3 py-2 text-[11px] text-[#9a4d09]">
                {ch.risk_reasons.join(' · ')}
              </div>
            )}
            {!readOnly && (
              <div className="mt-4 flex flex-col gap-2.5 border-t border-[#e5e3dc] pt-3.5 sm:flex-row sm:items-center">
                <input
                  value={notes[ch.id] ?? ''}
                  onChange={(e) => setNotes((prev) => ({ ...prev, [ch.id]: e.target.value }))}
                  placeholder="Optional architectural oversight note..."
                  className="flex-1 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
                <div className="flex items-center gap-2">
                  {onOpenTrain && (
                    <button
                      type="button"
                      onClick={onOpenTrain}
                      className="rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs font-medium text-[#57554e] hover:text-[#111110]"
                    >
                      View on Train
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={busyId === ch.id}
                    onClick={() => void approveTier2(ch)}
                    className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                  >
                    <Check className="h-3.5 w-3.5" />
                    Approve &amp; Queue Train
                  </button>
                </div>
              </div>
            )}
          </div>
        </article>
      ))}

      {pendingApprovals.map((ap) => {
        const run = runs.find((r) => r.id === ap.run_id);
        return (
          <article
            key={ap.id}
            className="overflow-visible rounded-xl border border-[#d4d1c7] bg-white shadow-[0_1px_2px_rgba(17,17,16,0.04)]"
          >
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-t-xl border-b border-[#e5e3dc] bg-[#faf9f6] px-4 py-2.5">
              <div className="flex items-center gap-2">
                <ShieldAlert className="h-3.5 w-3.5 text-[#d9481e]" />
                <span className="font-mono-code text-[11px] font-semibold uppercase tracking-wider text-[#111110]">
                  Approval · {ap.kind.replace('_', ' ')}
                </span>
              </div>
              <div className="flex items-center gap-2">
                {run && (
                  <button
                    type="button"
                    onClick={() => onSelectRun(run.id)}
                    className="font-mono-code text-xs text-[#57554e] hover:text-[#111110] hover:underline"
                  >
                    {run.repo} @ {run.branch}
                  </button>
                )}
                <OpenInHarnessPopover
                  compact
                  label="Open in AGY"
                  catalog={catalog}
                  repo={run?.repo}
                  workdir={run?.worktree_path}
                  runId={ap.run_id}
                  title={ap.summary}
                  promptBrief={ap.command_preview ? `${ap.summary} (${ap.command_preview})` : ap.summary}
                />
              </div>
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
