import {
  AlertTriangle,
  CheckCircle2,
  GitCommitHorizontal,
  GitMerge,
  Layers,
  Plus,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Wrench,
  X,
  Zap,
} from 'lucide-react';
import { useMemo, useState, type FormEvent } from 'react';
import { api } from '../api';
import { OpenInHarnessPopover } from '../components/OpenInHarnessPopover';
import { ALL_HARNESS_OPTIONS, HarnessBadge, KpiStrip, PageHeader } from '../components/ui';
import type { ChangeUnit, FactoryProject, HarnessCatalog, MergeBatch } from '../types';

interface Props {
  changes: ChangeUnit[];
  batches: MergeBatch[];
  projects: FactoryProject[];
  catalog: HarnessCatalog | null;
  activeClient: string;
  readOnly: boolean;
  onRefresh: () => void;
  onSelectTask: (taskId: string) => void;
  onSelectRun: (runId: string) => void;
}

type LaneFilter = 'all' | 'needs_architect' | 'queued' | 'verifying' | 'evicted' | 'landed';

export function ChangesView({
  changes,
  batches,
  projects,
  catalog,
  activeClient,
  readOnly,
  onRefresh,
  onSelectTask,
  onSelectRun,
}: Props) {
  const [lane, setLane] = useState<LaneFilter>('all');
  const [repoFilter, setRepoFilter] = useState('');
  const [newOpen, setNewOpen] = useState(false);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');

  // New Change Unit form
  const [repoName, setRepoName] = useState(projects[0]?.name || 'matthewmc1/darkfactory');
  const [title, setTitle] = useState('');
  const [intent, setIntent] = useState('');
  const [scopes, setScopes] = useState('docs/**');
  const [authorHarness, setAuthorHarness] = useState('pi');
  const [simulateConflict, setSimulateConflict] = useState(false);

  const projectByName = useMemo(() => {
    const m = new Map<string, FactoryProject>();
    projects.forEach((p) => m.set(p.name, p));
    return m;
  }, [projects]);

  const visibleChanges = useMemo(() => {
    return changes.filter((c) => {
      if (repoFilter && c.repo_name !== repoFilter) return false;
      if (lane !== 'all' && c.train_state !== lane) return false;
      return true;
    });
  }, [changes, repoFilter, lane]);

  const counts = useMemo(
    () => ({
      queued: changes.filter((c) => c.train_state === 'queued').length,
      architect: changes.filter((c) => c.train_state === 'needs_architect').length,
      verifying: changes.filter((c) => c.train_state === 'verifying').length,
      conflicts: changes.filter((c) => c.conflict_state === 'first_class_conflict').length,
      landed: changes.filter((c) => c.train_state === 'landed').length,
      evicted: changes.filter((c) => c.train_state === 'evicted').length,
    }),
    [changes],
  );

  const latestThroughput = batches[0]?.throughput_per_day_est ?? Math.max(1200, counts.queued * 1200);

  const handleRunTrain = async () => {
    setBusyKey('run-train');
    setError('');
    setNotice('');
    try {
      const res = await api.runMergeTrain(repoFilter || undefined);
      setNotice(res.outcome.summary);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Speculative batch run failed');
    } finally {
      setBusyKey(null);
    }
  };

  const handleReview = async (ch: ChangeUnit, mode: 'adversarial' | 'architect_approve') => {
    setBusyKey('rev-' + ch.id);
    setError('');
    setNotice('');
    try {
      const updated = await api.reviewChange(ch.id, { mode });
      setNotice(
        mode === 'architect_approve'
          ? `Approved Tier-2 Change ${updated.change_id} — queued for Speculative Merge Train.`
          : `Cross-model audit by ${updated.reviewer_harness} passed for ${updated.change_id} — queued on train.`,
      );
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Review action failed');
    } finally {
      setBusyKey(null);
    }
  };

  const handleResolveConflict = async (ch: ChangeUnit) => {
    setBusyKey('conf-' + ch.id);
    setError('');
    setNotice('');
    try {
      const updated = await api.resolveChangeConflict(ch.id);
      setNotice(`Resolved first-class conflict on Change ID ${updated.change_id} and re-queued cleanly.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Conflict resolution failed');
    } finally {
      setBusyKey(null);
    }
  };

  const handleCreateChange = async (e: FormEvent) => {
    e.preventDefault();
    setBusyKey('create-change');
    setError('');
    setNotice('');
    try {
      const created = await api.createChange({
        repo_name: repoName.trim(),
        title: title.trim(),
        intent_summary: intent.trim() || title.trim(),
        author_harness: authorHarness,
        scope_paths: scopes
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
        simulate_conflict: simulateConflict,
      });
      setTitle('');
      setIntent('');
      setSimulateConflict(false);
      setNewOpen(false);
      setNotice(
        `Created Change ID ${created.change_id} classified as ${tierLabel(created.risk_tier)} (${created.train_state}).`,
      );
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to stack change');
    } finally {
      setBusyKey(null);
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={activeClient ? `${activeClient} · Next-Gen VCS & Merge Train` : 'Next-Gen Source Control · Change-ID Stacks'}
        title="Speculative Merge Train"
        subtitle="Stable Change IDs (jj colocated / git worktree), deterministic Tier 0–2 risk routing, cross-model adversarial review, first-class non-blocking conflicts, and speculative batch landing with automated binary bisect."
        actions={
          !readOnly && (
            <>
              <button
                type="button"
                onClick={() => {
                  setRepoName(repoFilter || projects[0]?.name || 'matthewmc1/darkfactory');
                  setNewOpen(true);
                }}
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
              >
                <Plus className="h-3.5 w-3.5" />
                Stack Change
              </button>
              <button
                type="button"
                disabled={busyKey === 'run-train' || counts.queued === 0}
                onClick={() => void handleRunTrain()}
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#d9481e] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#bf3c16] disabled:opacity-40 sm:min-h-0"
              >
                <Zap className="h-3.5 w-3.5" />
                {busyKey === 'run-train'
                  ? 'Speculating & Bisecting...'
                  : `Run Speculative Batch (${counts.queued})`}
              </button>
            </>
          )
        }
      />

      <KpiStrip
        items={[
          {
            label: 'Projected Velocity',
            value: `${latestThroughput.toLocaleString()}/day`,
            caption: 'Speculative batch vs ~240/day serial CI',
            tone: 'emerald',
          },
          {
            label: 'Queued on Train',
            value: counts.queued,
            caption: `${counts.conflicts} first-class non-blocking conflict${counts.conflicts === 1 ? '' : 's'}`,
          },
          {
            label: 'Tier-2 Architect Gates',
            value: counts.architect,
            caption: 'Schema, auth, infra & payments oversight',
            tone: counts.architect > 0 ? 'ember' : 'default',
          },
          {
            label: 'Landed Atomically',
            value: counts.landed,
            caption: `${batches.length} speculative batch run${batches.length === 1 ? '' : 's'}`,
          },
        ]}
      />

      {/* Filter Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {(
            [
              ['all', `All (${changes.length})`],
              ['needs_architect', `Tier-2 Oversight (${counts.architect})`],
              ['queued', `Queued (${counts.queued})`],
              ['verifying', `Adversarial Audit (${counts.verifying})`],
              ['evicted', `Evicted (${counts.evicted})`],
              ['landed', `Landed (${counts.landed})`],
            ] as const
          ).map(([k, lbl]) => (
            <button
              key={k}
              type="button"
              onClick={() => setLane(k)}
              className={`rounded-md border px-2.5 py-1 text-[11px] font-medium transition ${
                lane === k
                  ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                  : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#d4d1c7]'
              }`}
            >
              {lbl}
            </button>
          ))}
        </div>

        <select
          aria-label="Filter changes by repository"
          value={repoFilter}
          onChange={(e) => setRepoFilter(e.target.value)}
          className="font-mono-code rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#57554e]"
        >
          <option value="">All repositories</option>
          {projects.map((p) => (
            <option key={p.id} value={p.name}>
              {p.name}
            </option>
          ))}
        </select>
      </div>

      {notice && (
        <div className="rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-4 py-2.5 text-xs text-[#0e6b44]">
          {notice}
        </div>
      )}
      {error && (
        <div
          role="alert"
          className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-4 py-2.5 text-xs font-medium text-[#b91c1c]"
        >
          {error}
        </div>
      )}

      {/* Stacked Change Units List */}
      <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
        {visibleChanges.map((ch) => {
          const proj = projectByName.get(ch.repo_name);
          const verdict = String(ch.verification?.adversarial_verdict || '');
          const bisectNote = String(ch.verification?.bisect_eviction || '');
          return (
            <div key={ch.id} className="p-4 transition hover:bg-[#faf9f6]/70">
              <div className="flex flex-col justify-between gap-3 lg:flex-row lg:items-start">
                <div className="min-w-0 flex-1 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono-code inline-flex items-center gap-1 rounded-md border border-[#d4d1c7] bg-[#faf9f6] px-2 py-0.5 text-[11px] font-semibold text-[#111110]">
                      <GitCommitHorizontal className="h-3 w-3 text-[#d9481e]" />
                      {ch.change_id}
                    </span>
                    <span className={`rounded-md border px-2 py-0.5 text-[10px] font-semibold uppercase ${tierBadge(ch.risk_tier)}`}>
                      {tierLabel(ch.risk_tier)}
                    </span>
                    <span className={`rounded-md border px-2 py-0.5 text-[10px] font-medium uppercase ${trainStateBadge(ch.train_state)}`}>
                      {ch.train_state.replace('_', ' ')}
                    </span>
                    {ch.conflict_state === 'first_class_conflict' && (
                      <span className="inline-flex items-center gap-1 rounded-md border border-[#fde68a] bg-[#fffbeb] px-2 py-0.5 text-[10px] font-semibold text-[#9a4d09]">
                        <AlertTriangle className="h-3 w-3" />
                        First-Class Conflict (Non-Blocking)
                      </span>
                    )}
                    <span className="font-mono-code text-[11px] text-[#8a877f]">
                      {ch.repo_name} · {ch.vcs_mode}
                    </span>
                  </div>

                  <h3 className="text-sm font-semibold text-[#111110]">{ch.title}</h3>
                  {ch.intent_summary && (
                    <p className="text-xs leading-relaxed text-[#57554e]">{ch.intent_summary}</p>
                  )}

                  <div className="flex flex-wrap items-center gap-2 pt-0.5">
                    <span className="text-[11px] text-[#8a877f]">Author:</span>
                    <HarnessBadge harness={ch.author_harness} />
                    {ch.reviewer_harness && (
                      <>
                        <span className="text-[11px] text-[#8a877f]">Adversarial Audit:</span>
                        <HarnessBadge harness={ch.reviewer_harness} />
                      </>
                    )}
                    {verdict && (
                      <span className="font-mono-code text-[10px] text-[#0e6b44]">
                        verdict: {verdict}
                      </span>
                    )}
                    {ch.parent_change_id && (
                      <span className="font-mono-code inline-flex items-center gap-1 text-[10px] text-[#8a877f]">
                        <Layers className="h-3 w-3" /> stacked on {ch.parent_change_id}
                      </span>
                    )}
                    {ch.task_id && (
                      <button
                        type="button"
                        onClick={() => onSelectTask(ch.task_id!)}
                        className="font-mono-code text-[10px] font-medium text-[#111110] underline decoration-[#d4d1c7] hover:decoration-[#111110]"
                      >
                        {ch.task_id}
                      </button>
                    )}
                    {ch.run_id && (
                      <button
                        type="button"
                        onClick={() => onSelectRun(ch.run_id!)}
                        className="font-mono-code text-[10px] font-medium text-[#57554e] hover:text-[#111110] hover:underline"
                      >
                        {ch.run_id}
                      </button>
                    )}
                  </div>

                  {ch.risk_reasons.length > 0 && (
                    <div className="text-[11px] text-[#8a877f]">
                      Risk classification: {ch.risk_reasons.join(' · ')}
                    </div>
                  )}
                  {bisectNote && (
                    <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-2.5 py-1.5 text-[11px] text-[#b91c1c]">
                      {bisectNote}
                    </div>
                  )}
                </div>

                {/* Action Cluster + Embedded Open in AGY / Pi */}
                <div className="flex flex-wrap items-center gap-1.5">
                  {!readOnly && ch.train_state === 'needs_architect' && (
                    <button
                      type="button"
                      disabled={busyKey === 'rev-' + ch.id}
                      onClick={() => void handleReview(ch, 'architect_approve')}
                      className="inline-flex min-h-[36px] items-center gap-1 rounded-lg bg-[#d9481e] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#bf3c16] disabled:opacity-50 sm:min-h-0"
                    >
                      <ShieldCheck className="h-3.5 w-3.5" />
                      Approve &amp; Queue
                    </button>
                  )}
                  {!readOnly && ch.train_state === 'verifying' && (
                    <button
                      type="button"
                      disabled={busyKey === 'rev-' + ch.id}
                      onClick={() => void handleReview(ch, 'adversarial')}
                      className="inline-flex min-h-[36px] items-center gap-1 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                    >
                      <Sparkles className="h-3.5 w-3.5" />
                      Run Adversarial Audit
                    </button>
                  )}
                  {!readOnly &&
                    (ch.conflict_state === 'first_class_conflict' || ch.train_state === 'evicted') && (
                      <button
                        type="button"
                        disabled={busyKey === 'conf-' + ch.id}
                        onClick={() => void handleResolveConflict(ch)}
                        className="inline-flex min-h-[36px] items-center gap-1 rounded-lg border border-[#fde68a] bg-[#fffbeb] px-2.5 py-1.5 text-xs font-medium text-[#9a4d09] hover:bg-[#fef3c7] disabled:opacity-50 sm:min-h-0"
                      >
                        <Wrench className="h-3 w-3" />
                        Resolve &amp; Re-Queue
                      </button>
                    )}

                  <OpenInHarnessPopover
                    compact
                    label="Open in AGY"
                    catalog={catalog}
                    repo={ch.repo_name}
                    workdir={proj?.local_path}
                    taskId={ch.task_id}
                    runId={ch.run_id}
                    title={`Change ${ch.change_id}: ${ch.title}`}
                    promptBrief={`Inspect Change ID ${ch.change_id} (${ch.risk_tier}) in ${ch.repo_name}: ${ch.intent_summary}`}
                  />
                </div>
              </div>
            </div>
          );
        })}

        {visibleChanges.length === 0 && (
          <div className="bg-paper-dots px-6 py-12 text-center text-xs text-[#8a877f]">
            No stacked Change Units match this lane. Click “Stack Change” or promote a task to queue changes on the Speculative Merge Train.
          </div>
        )}
      </div>

      {/* Speculative Merge Batch Ledger */}
      {batches.length > 0 && (
        <section className="space-y-2.5">
          <div className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wider text-[#57554e]">
            <GitMerge className="h-3.5 w-3.5" />
            Speculative Batch &amp; Binary Bisect Ledger ({batches.length})
          </div>
          <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
            {batches.slice(0, 8).map((b) => (
              <div key={b.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 text-xs">
                <div className="min-w-0 flex-1 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono-code font-semibold text-[#111110]">{b.id}</span>
                    <span
                      className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold uppercase ${
                        b.status === 'landed'
                          ? 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]'
                          : 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]'
                      }`}
                    >
                      {b.status.replace('_', ' ')}
                    </span>
                    <span className="font-mono-code text-[11px] text-[#8a877f]">
                      {b.change_ids.length} change{b.change_ids.length === 1 ? '' : 's'} · {b.repo_name}
                    </span>
                    {b.bisect_steps > 0 && (
                      <span className="inline-flex items-center gap-1 text-[11px] font-medium text-[#b91c1c]">
                        <ShieldAlert className="h-3 w-3" />
                        Bisect evicted {b.evicted_change_id} in {b.bisect_steps} step(s)
                      </span>
                    )}
                  </div>
                  <p className="text-[#57554e]">{b.note}</p>
                </div>
                <div className="font-mono-code tabular-nums flex items-center gap-2 text-[11px] font-semibold text-[#0e6b44]">
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  {b.throughput_per_day_est.toLocaleString()}/day
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Stack New Change Modal */}
      {newOpen && (
        <div
          className="fixed inset-0 z-50 flex items-end justify-center bg-[#111110]/25 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
          onClick={() => setNewOpen(false)}
        >
          <div
            className="max-h-[90vh] w-full max-w-lg overflow-y-auto rounded-t-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_24px_60px_rgba(17,17,16,0.16)] sm:rounded-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between border-b border-[#e5e3dc] pb-3">
              <div>
                <h2 className="text-[15px] font-semibold text-[#111110]">Stack New Change Unit</h2>
                <p className="mt-0.5 text-xs text-[#8a877f]">
                  Assigns a stable Change ID and automatically classifies Tier 0 / Tier 1 / Tier 2 risk.
                </p>
              </div>
              <button type="button" onClick={() => setNewOpen(false)} className="text-[#8a877f] hover:text-[#111110]">
                <X className="h-4 w-4" />
              </button>
            </div>
            <form onSubmit={handleCreateChange} className="space-y-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Repository</label>
                  <input
                    required
                    value={repoName}
                    onChange={(e) => setRepoName(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Authoring Harness</label>
                  <select
                    value={authorHarness}
                    onChange={(e) => setAuthorHarness(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    {ALL_HARNESS_OPTIONS.map((h) => (
                      <option key={h.id} value={h.id}>
                        {h.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Change Title</label>
                <input
                  required
                  placeholder="e.g. Add structured retry backoff telemetry"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Intent Summary (Semantic Review)</label>
                <textarea
                  rows={2}
                  placeholder="Why this change exists and what invariants it preserves..."
                  value={intent}
                  onChange={(e) => setIntent(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">
                  Scope Paths (drives Tier 0 / 1 / 2 risk classification)
                </label>
                <input
                  value={scopes}
                  onChange={(e) => setScopes(e.target.value)}
                  placeholder="docs/** or internal/payments/**"
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <label className="flex cursor-pointer items-center gap-2 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2 text-xs text-[#57554e]">
                <input
                  type="checkbox"
                  checked={simulateConflict}
                  onChange={(e) => setSimulateConflict(e.target.checked)}
                />
                <span>Simulate first-class non-blocking conflict (demonstrates binary bisect eviction)</span>
              </label>
              <div className="flex justify-end gap-2 border-t border-[#e5e3dc] pt-3">
                <button
                  type="button"
                  onClick={() => setNewOpen(false)}
                  className="rounded-lg border border-[#d4d1c7] px-3.5 py-2 text-xs text-[#57554e]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busyKey === 'create-change'}
                  className="rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6]"
                >
                  Stack Change
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}

function tierLabel(tier: string): string {
  switch (tier) {
    case 'tier0_auto':
      return 'Tier 0 · Auto';
    case 'tier2_architect':
      return 'Tier 2 · Architect';
    default:
      return 'Tier 1 · Adversarial';
  }
}

function tierBadge(tier: string): string {
  switch (tier) {
    case 'tier0_auto':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'tier2_architect':
      return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
    default:
      return 'border-[#bfdbfe] bg-[#eff6ff] text-[#1d4ed8]';
  }
}

function trainStateBadge(state: string): string {
  switch (state) {
    case 'landed':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'needs_architect':
    case 'evicted':
      return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
    case 'queued':
      return 'border-[#111110] bg-[#111110] text-[#faf9f6]';
    default:
      return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
  }
}
