import {
  Activity,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Clock,
  Code2,
  ExternalLink,
  FileCode2,
  FlaskConical,
  GitBranch,
  RefreshCw,
  Terminal,
  XCircle,
} from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { api } from '../api';
import { productDisplayName } from '../lib/format';
import type { AppObjective, WorkerJob, WorkerJobLiveResp } from '../types';

interface Props {
  job: WorkerJob;
  objectives: AppObjective[];
  readOnly: boolean;
  onRefresh: () => void;
  onNotice?: (msg: string) => void;
}

const STAGES = [
  { key: 'queued', label: 'Queued' },
  { key: 'worktree', label: 'Worktree' },
  { key: 'coding', label: 'Coding' },
  { key: 'verifying', label: 'Verifying' },
  { key: 'opening_pr', label: 'Open PR' },
] as const;

function inferStageFromJob(job: WorkerJob): string {
  if (job.status === 'queued') return 'queued';
  if (job.status === 'leased') return 'worktree';
  if (job.status === 'completed') return 'completed';
  if (job.status === 'failed') return 'failed';
  if (job.status === 'cancelled') return 'cancelled';
  const low = (job.result_summary || '').toLowerCase();
  if (low.includes('pushing') || low.includes('opening github pr') || low.includes('opened pr')) return 'opening_pr';
  if (low.includes('verifying')) return 'verifying';
  if (low.includes('running ') || low.includes('retry ')) return 'coding';
  return 'worktree';
}

function stageIndex(stage: string): number {
  switch (stage) {
    case 'queued':
      return 0;
    case 'worktree':
      return 1;
    case 'coding':
      return 2;
    case 'verifying':
      return 3;
    case 'opening_pr':
      return 4;
    case 'completed':
      return 5;
    default:
      return 1;
  }
}

function formatDuration(totalSec: number): string {
  if (totalSec <= 0) return 'just now';
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  if (m === 0) return `${s}s`;
  return `${m}m ${s}s`;
}

function elapsedFromJob(job: WorkerJob): number {
  const start = Date.parse(job.leased_at || job.created_at || '');
  if (Number.isNaN(start)) return 0;
  const end = job.completed_at ? Date.parse(job.completed_at) : Date.now();
  return Math.max(0, Math.floor((end - start) / 1000));
}

export function ActiveBuildCard({ job, objectives, readOnly, onRefresh, onNotice }: Props) {
  const [expanded, setExpanded] = useState(false);
  const [showDiff, setShowDiff] = useState(false);
  const [showAllChecks, setShowAllChecks] = useState(false);
  const [expandedFailLogs, setExpandedFailLogs] = useState<Record<string, boolean>>({});
  const [expandedPriorAttempts, setExpandedPriorAttempts] = useState<Record<number, boolean>>({});
  const [live, setLive] = useState<WorkerJobLiveResp | null>(null);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);

  const isActive = job.status === 'running' || job.status === 'leased';
  const stage = live?.stage || inferStageFromJob(job);
  const curIdx = stageIndex(stage);
  const elapsedSec = live?.elapsed_sec ?? elapsedFromJob(job);
  const productName = productDisplayName(job.app_name, objectives, job.repo_name);
  const ver = live?.verification;

  const fetchLive = useCallback(
    async (withDiff = showDiff) => {
      setLoading(true);
      try {
        const res = await api.getWorkerJobLive(job.id, withDiff);
        setLive(res);
      } catch {
        // Keep last known snapshot on transient poll error.
      } finally {
        setLoading(false);
      }
    },
    [job.id, showDiff],
  );

  // Auto-refresh live worktree files, verification checks & streaming logs every 3s while expanded and active.
  useEffect(() => {
    if (!expanded) return;
    void fetchLive(showDiff);
    if (job.status !== 'running' && job.status !== 'leased' && job.status !== 'queued') return;
    const id = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void fetchLive(showDiff);
      }
    }, 3000);
    return () => window.clearInterval(id);
  }, [expanded, showDiff, job.status, fetchLive]);

  const stageLabel =
    stage === 'coding'
      ? 'Coding'
      : stage === 'verifying'
        ? 'Verifying Tests'
        : stage === 'opening_pr'
          ? 'Opening PR'
          : stage === 'worktree'
            ? 'Preparing Worktree'
            : stage === 'queued'
              ? 'Queued'
              : job.status;

  return (
    <div className="overflow-hidden rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 transition hover:border-[#d4d1c7]">
      {/* Interactive Summary Row */}
      <button
        type="button"
        onClick={() => setExpanded((v) => !v)}
        className="flex w-full items-start justify-between gap-3 p-3.5 text-left transition hover:bg-white"
      >
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <span
              className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                isActive
                  ? 'bg-[#e7f4ee] text-[#0e6b44]'
                  : job.status === 'queued'
                    ? 'bg-[#fef4e5] text-[#9a5504]'
                    : 'bg-[#fdeceb] text-[#b42318]'
              }`}
            >
              {isActive && <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-[#0e6b44]" />}
              {stageLabel}
            </span>
            <span className="rounded bg-white px-1.5 py-0.5 text-[10px] font-semibold text-[#111110] ring-1 ring-[#e5e3dc]">
              {productName}
            </span>
            {job.github_issue_number ? (
              <span className="font-mono-code text-[11px] text-[#8a877f]">#{job.github_issue_number}</span>
            ) : null}
            <span className="inline-flex items-center gap-1 text-[10px] tabular-nums text-[#8a877f]">
              <Clock className="h-2.5 w-2.5" />
              {formatDuration(elapsedSec)}
            </span>
            {live && live.changed_files.length > 0 && (
              <span className="inline-flex items-center gap-1 rounded bg-[#eef4ff] px-1.5 py-0.5 text-[10px] font-medium text-[#1d4ed8]">
                <FileCode2 className="h-2.5 w-2.5" />
                {live.changed_files.length} file{live.changed_files.length === 1 ? '' : 's'}
              </span>
            )}
            {ver && ver.attempt && ver.attempt > 1 && (
              <span
                title={
                  ver.prior_attempts?.[ver.prior_attempts.length - 1]?.failed_checks?.length
                    ? `Retrying after: ${ver.prior_attempts[ver.prior_attempts.length - 1]!.failed_checks!.join(', ')}`
                    : `Verification retry attempt ${ver.attempt}`
                }
                className="rounded bg-[#fef4e5] px-1.5 py-0.5 font-mono-code text-[10px] font-semibold text-[#9a5504]"
              >
                Attempt {ver.attempt}/{ver.max_attempts || 3}
              </span>
            )}
            {ver && ver.total_seen > 0 && (
              <span
                className={`inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-medium ${
                  ver.failed_count > 0
                    ? 'bg-[#fdeceb] text-[#b42318]'
                    : 'bg-[#e7f4ee] text-[#0e6b44]'
                }`}
              >
                <FlaskConical className="h-2.5 w-2.5" />
                {ver.passed_count} pass
                {ver.failed_count > 0 ? ` · ${ver.failed_count} fail` : ''}
                {ver.active_progress ? ` · ${ver.active_progress}` : ''}
              </span>
            )}
          </div>

          <div className="mt-1 text-xs font-semibold text-[#111110]">{job.title}</div>
          {job.result_summary && (
            <p className="mt-0.5 truncate text-[11px] text-[#57554e]">{job.result_summary}</p>
          )}
        </div>

        <span className="mt-0.5 inline-flex shrink-0 items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2 py-1 text-[10px] font-medium text-[#57554e]">
          {expanded ? 'Hide' : stage === 'verifying' ? 'Inspect Checks' : 'Live X-Ray'}
          {expanded ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
        </span>
      </button>

      {/* Expanded Live Build X-Ray Inspector */}
      {expanded && (
        <div className="space-y-3.5 border-t border-[#e5e3dc] bg-white p-3.5 sm:p-4">
          {/* 5-Stage Visual Stepper */}
          <div className="grid grid-cols-5 gap-1.5">
            {STAGES.map((st, idx) => {
              const done = curIdx > idx;
              const current = curIdx === idx && job.status !== 'failed' && job.status !== 'cancelled';
              return (
                <div key={st.key} className="min-w-0">
                  <div
                    className={`h-1.5 w-full rounded-full transition-all ${
                      done
                        ? 'bg-[#0e6b44]'
                        : current
                          ? 'animate-pulse bg-[#d9481e]'
                          : 'bg-[#efede7]'
                    }`}
                  />
                  <div
                    className={`mt-1 truncate text-[10px] font-medium ${
                      done ? 'text-[#0e6b44]' : current ? 'font-semibold text-[#111110]' : 'text-[#8a877f]'
                    }`}
                  >
                    {st.label}
                  </div>
                </div>
              );
            })}
          </div>

          {/* Live Branch, Runner & Action Bar */}
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-[#faf9f6] px-3 py-2 text-[11px]">
            <div className="flex flex-wrap items-center gap-2.5 text-[#57554e]">
              <span className="font-mono-code font-medium text-[#111110]">{live?.runner || job.preferred_runner || 'claude-max'}</span>
              {live?.branch && (
                <span className="inline-flex items-center gap-1 font-mono-code text-[10px] text-[#57554e]">
                  <GitBranch className="h-3 w-3" />
                  {live.branch}
                </span>
              )}
              {live?.worktree_path && (
                <span className="rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                  Worktree active
                </span>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                disabled={loading}
                onClick={() => void fetchLive(showDiff)}
                className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2 py-1 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
              >
                <RefreshCw className={`h-2.5 w-2.5 ${loading ? 'animate-spin' : ''}`} />
                Refresh
              </button>
              {job.github_issue_number ? (
                <a
                  href={`https://github.com/${job.repo_name}/issues/${job.github_issue_number}`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2 py-1 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
                >
                  Issue #{job.github_issue_number}
                  <ExternalLink className="h-2.5 w-2.5" />
                </a>
              ) : null}
              {!readOnly && (
                <button
                  type="button"
                  disabled={busy !== null}
                  onClick={async () => {
                    setBusy('orca');
                    try {
                      const r = await api.orcaHandoff({
                        kind: job.github_issue_number ? 'issue' : 'app',
                        repo_name: job.repo_name,
                        app_name: job.app_name || undefined,
                        issue_number: job.github_issue_number || undefined,
                      });
                      onNotice?.(r.message || 'Opened in Orca.');
                    } finally {
                      setBusy(null);
                    }
                  }}
                  className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2 py-1 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
                >
                  Orca
                  <ExternalLink className="h-2.5 w-2.5" />
                </button>
              )}
              {!readOnly && job.status === 'queued' && (
                <button
                  type="button"
                  disabled={busy !== null}
                  onClick={async () => {
                    setBusy('cancel');
                    try {
                      await api.cancelWorkerJob(job.id);
                      onNotice?.(`Cancelled queued job ${job.id}.`);
                      onRefresh();
                    } finally {
                      setBusy(null);
                    }
                  }}
                  className="inline-flex items-center gap-1 rounded-md border border-[#f6c5c2] bg-white px-2 py-1 text-[10px] font-medium text-[#b42318] hover:bg-[#fdeceb]"
                >
                  <XCircle className="h-2.5 w-2.5" />
                  Cancel
                </button>
              )}
            </div>
          </div>

          {/* Live Verification Phase Monitor (per-check progress, active sub-command & live sub-check output) */}
          {ver && (
            <div className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6] p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="inline-flex items-center gap-1.5 text-[11px] font-semibold text-[#111110]">
                    <FlaskConical className="h-3.5 w-3.5 text-[#d9481e]" />
                    Verification Checks
                  </span>
                  {ver.attempt && ver.max_attempts ? (
                    <span className="rounded bg-white px-1.5 py-0.5 font-mono-code text-[10px] text-[#57554e] ring-1 ring-[#e5e3dc]">
                      Attempt {ver.attempt}/{ver.max_attempts}
                    </span>
                  ) : null}
                  {ver.elapsed_sec > 0 && (
                    <span className="inline-flex items-center gap-1 text-[10px] tabular-nums text-[#8a877f]">
                      <Clock className="h-2.5 w-2.5" />
                      {formatDuration(ver.elapsed_sec)}
                    </span>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-1.5 text-[10px] font-semibold">
                  {ver.passed_count > 0 && (
                    <span className="rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[#0e6b44]">
                      ✓ {ver.passed_count} passed
                    </span>
                  )}
                  {ver.failed_count > 0 && (
                    <span className="rounded-full bg-[#fdeceb] px-2 py-0.5 text-[#b42318]">
                      ✕ {ver.failed_count} failed
                    </span>
                  )}
                  {ver.running_count > 0 && (
                    <span className="inline-flex items-center gap-1 rounded-full bg-[#fef4e5] px-2 py-0.5 text-[#9a5504]">
                      <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-[#d9481e]" />
                      {ver.running_count} running
                    </span>
                  )}
                  {ver.active_progress && (
                    <span className="rounded-full bg-[#eef4ff] px-2 py-0.5 font-mono-code text-[#1d4ed8]">
                      {ver.active_progress}
                    </span>
                  )}
                </div>
              </div>

              {ver.command && (
                <div className="mt-1.5 truncate font-mono-code text-[10px] text-[#8a877f]">
                  $ {ver.command}
                </div>
              )}

              {/* Prior Failed Attempt(s) — immediately explains WHY a run is on Attempt 2/3 or 3/3 */}
              {ver.prior_attempts && ver.prior_attempts.length > 0 && (
                <div className="mt-2.5 space-y-1.5">
                  {ver.prior_attempts.map((pa) => {
                    const isOpen = Boolean(expandedPriorAttempts[pa.attempt]);
                    const failedList = pa.failed_checks?.join(', ') || 'verification check failed';
                    return (
                      <div key={pa.attempt} className="rounded-lg border border-[#f5d0a9] bg-[#fef4e5]/60 p-2.5">
                        <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]">
                          <div className="min-w-0 flex-1 text-[#9a5504]">
                            <span className="font-semibold">
                              Why retrying (Attempt {pa.attempt}
                              {pa.max_attempts ? `/${pa.max_attempts}` : ''}):
                            </span>{' '}
                            <span>
                              {pa.passed_count} passed, {pa.failed_count || (pa.failed_checks?.length ?? 1)} failed —{' '}
                            </span>
                            <span className="font-mono-code text-[10px] font-semibold text-[#111110]">
                              {failedList}
                            </span>
                          </div>
                          {(pa.failure_excerpt || pa.agent_fix_note) && (
                            <button
                              type="button"
                              onClick={() =>
                                setExpandedPriorAttempts((prev) => ({ ...prev, [pa.attempt]: !prev[pa.attempt] }))
                              }
                              className="shrink-0 text-[10px] font-semibold text-[#9a5504] underline decoration-[#f5d0a9] underline-offset-2 hover:text-[#111110]"
                            >
                              {isOpen ? 'Hide details' : 'View failure & fix'}
                            </button>
                          )}
                        </div>
                        {pa.agent_fix_note && !isOpen && (
                          <p className="mt-1 line-clamp-1 text-[10px] text-[#57554e]">
                            <span className="font-semibold text-[#111110]">Agent fix: </span>
                            {pa.agent_fix_note}
                          </p>
                        )}
                        {isOpen && (
                          <div className="mt-2 space-y-1.5">
                            {pa.agent_fix_note && (
                              <div className="rounded-md border border-[#efede7] bg-white px-2.5 py-1.5 text-[10px] text-[#57554e]">
                                <span className="font-semibold text-[#111110]">Agent fix attempt: </span>
                                {pa.agent_fix_note}
                              </div>
                            )}
                            {pa.failure_excerpt && (
                              <pre className="max-h-36 overflow-auto whitespace-pre-wrap break-words rounded-md bg-[#161614] p-2 font-mono-code text-[10px] leading-relaxed text-[#f4f3ee]">
                                {pa.failure_excerpt}
                              </pre>
                            )}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}

              {/* Inline Failed Checks Callout — surfaces exact failing sub-tests & focused failure log immediately */}
              {ver.checks.some((c) => c.status === 'fail') && (
                <div className="mt-2.5 space-y-1.5">
                  {ver.checks
                    .filter((c) => c.status === 'fail')
                    .map((fc, fIdx) => {
                      const fKey = `${fc.name}-${fIdx}`;
                      const logOpen = Boolean(expandedFailLogs[fKey]);
                      return (
                        <div key={fKey} className="rounded-lg border border-[#f4b4ae] bg-[#fdeceb]/70 p-2.5">
                          <div className="flex flex-wrap items-start justify-between gap-2">
                            <div className="min-w-0 flex-1">
                              <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
                                <span className="rounded bg-[#b42318] px-1.5 py-0.5 text-[9px] font-bold uppercase text-white">
                                  Failed Check
                                </span>
                                <span className="font-semibold text-[#111110]">{fc.name}</span>
                                {fc.duration_sec !== undefined && fc.duration_sec > 0 && (
                                  <span className="font-mono-code text-[10px] text-[#8a877f]">
                                    {formatDuration(fc.duration_sec)}
                                  </span>
                                )}
                              </div>
                              {fc.failure_summary && (
                                <p className="mt-1 font-mono-code text-[10px] leading-relaxed text-[#b42318]">
                                  {fc.failure_summary}
                                </p>
                              )}
                            </div>
                            {fc.failure_excerpt && (
                              <button
                                type="button"
                                onClick={() =>
                                  setExpandedFailLogs((prev) => ({ ...prev, [fKey]: !prev[fKey] }))
                                }
                                className="shrink-0 rounded-md border border-[#f4b4ae] bg-white px-2 py-0.5 text-[10px] font-semibold text-[#b42318] hover:bg-[#fdeceb]"
                              >
                                {logOpen ? 'Hide Failure Log' : 'Show Failure Log'}
                              </button>
                            )}
                          </div>
                          {logOpen && fc.failure_excerpt && (
                            <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words rounded-md bg-[#161614] p-2.5 font-mono-code text-[10px] leading-relaxed text-[#f4f3ee]">
                              {fc.failure_excerpt}
                            </pre>
                          )}
                        </div>
                      );
                    })}
                </div>
              )}

              {/* Currently Executing Check Spotlight */}
              {(ver.active_check || ver.active_sub_cmd) && (
                <div className="mt-2.5 rounded-lg border border-[#f5d0a9] bg-white p-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-1.5 text-[11px] font-semibold text-[#111110]">
                      <Activity className="h-3.5 w-3.5 shrink-0 animate-pulse text-[#d9481e]" />
                      <span className="truncate">{ver.active_check || 'Running verification check'}</span>
                    </div>
                    {ver.active_progress && (
                      <span className="shrink-0 font-mono-code text-[10px] font-semibold text-[#1d4ed8]">
                        {ver.active_progress}
                      </span>
                    )}
                  </div>
                  {ver.active_sub_cmd && (
                    <div className="mt-1 truncate font-mono-code text-[10px] text-[#57554e]">
                      ↳ {ver.active_sub_cmd}
                    </div>
                  )}
                </div>
              )}

              {/* Live Streaming Tail of Active (or Latest Failed) Sub-Check */}
              {ver.active_log_tail && (
                <div className="mt-2.5 rounded-lg border border-[#e5e3dc] bg-[#161614] p-2.5">
                  <div className="mb-1 flex items-center justify-between gap-2 text-[10px] font-semibold uppercase tracking-wider text-[#a8a69e]">
                    <span className="inline-flex items-center gap-1.5">
                      <Terminal className="h-3 w-3 text-[#fbbf24]" />
                      {ver.active_check ? `Live Tail: ${ver.active_check}` : 'Live Verification Output'}
                    </span>
                    <span className="font-mono-code text-[9px] font-normal text-[#8a877f]">auto-refreshes 3s</span>
                  </div>
                  <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words font-mono-code text-[10px] leading-relaxed text-[#f4f3ee]">
                    {ver.active_log_tail}
                  </pre>
                </div>
              )}

              {/* Structured Check Matrix */}
              {ver.checks.length > 0 && (
                <div className="mt-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                      Suite Progress ({ver.total_seen} check{ver.total_seen === 1 ? '' : 's'} seen)
                    </span>
                    {ver.checks.length > 8 && (
                      <button
                        type="button"
                        onClick={() => setShowAllChecks((v) => !v)}
                        className="text-[10px] font-medium text-[#111110] underline decoration-[#d4d1c7] underline-offset-2"
                      >
                        {showAllChecks ? 'Show recent 8' : `Show all ${ver.checks.length}`}
                      </button>
                    )}
                  </div>
                  <div className="mt-1.5 grid gap-1 sm:grid-cols-2">
                    {(showAllChecks ? ver.checks : ver.checks.slice(0, 8)).map((chk, idx) => (
                      <div
                        key={`${chk.name}-${idx}`}
                        className="flex items-center justify-between gap-2 rounded-md border border-[#efede7] bg-white px-2 py-1 text-[10px]"
                      >
                        <div className="flex min-w-0 items-center gap-1.5">
                          <span
                            className={`shrink-0 rounded px-1 py-0.5 text-[9px] font-bold uppercase ${
                              chk.status === 'running'
                                ? 'bg-[#fef4e5] text-[#9a5504]'
                                : chk.status === 'fail'
                                  ? 'bg-[#fdeceb] text-[#b42318]'
                                  : 'bg-[#e7f4ee] text-[#0e6b44]'
                            }`}
                          >
                            {chk.status === 'running' ? 'RUN' : chk.status === 'fail' ? 'FAIL' : 'PASS'}
                          </span>
                          <span className="truncate font-medium text-[#111110]" title={chk.name}>
                            {chk.name}
                          </span>
                        </div>
                        {chk.duration_sec ? (
                          <span className="shrink-0 font-mono-code text-[9px] tabular-nums text-[#8a877f]">
                            {chk.duration_sec}s
                          </span>
                        ) : chk.size_bytes ? (
                          <span className="shrink-0 font-mono-code text-[9px] tabular-nums text-[#8a877f]">
                            {chk.size_bytes >= 1024 ? `${Math.round(chk.size_bytes / 1024)}KB` : `${chk.size_bytes}B`}
                          </span>
                        ) : null}
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {ver.checks.length === 0 && !ver.active_log_tail && stage === 'verifying' && (
                <div className="mt-2 flex items-center gap-2 text-[11px] text-[#57554e]">
                  <Activity className="h-3.5 w-3.5 animate-pulse text-[#d9481e]" />
                  Starting test suite — waiting for the first check log to flush (refreshes every 3s).
                </div>
              )}
            </div>
          )}

          {/* Live Worktree Changed Files & Optional Unified Diff */}
          {live && live.changed_files.length > 0 && (
            <div className="rounded-xl border border-[#efede7] bg-[#faf9f6] p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-1.5 text-[11px] font-semibold text-[#111110]">
                  <FileCode2 className="h-3.5 w-3.5 text-[#1d4ed8]" />
                  Files Changed Live in Worktree ({live.changed_files.length})
                </div>
                <button
                  type="button"
                  onClick={() => {
                    const next = !showDiff;
                    setShowDiff(next);
                    void fetchLive(next);
                  }}
                  className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2 py-0.5 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
                >
                  <Code2 className="h-3 w-3" />
                  {showDiff ? 'Hide Live Diff' : 'Inspect Live Diff'}
                </button>
              </div>
              <div className="mt-2 grid gap-1 sm:grid-cols-2">
                {live.changed_files.map((cf) => (
                  <div key={cf.path} className="flex items-center gap-1.5 truncate font-mono-code text-[11px]">
                    <span
                      className={`w-5 shrink-0 rounded px-1 text-center text-[9px] font-bold ${
                        cf.status.includes('?') || cf.status.includes('A')
                          ? 'bg-[#e7f4ee] text-[#0e6b44]'
                          : cf.status.includes('D')
                            ? 'bg-[#fdeceb] text-[#b42318]'
                            : 'bg-[#fef4e5] text-[#9a5504]'
                      }`}
                    >
                      {cf.status}
                    </span>
                    <span className="truncate text-[#111110]">{cf.path}</span>
                  </div>
                ))}
              </div>
              {live.diff_stat && (
                <pre className="mt-2 overflow-x-auto border-t border-[#e5e3dc] pt-2 font-mono-code text-[10px] text-[#57554e]">
                  {live.diff_stat}
                </pre>
              )}
              {showDiff && live.live_diff && (
                <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-[#161614] p-2.5 font-mono-code text-[10px] text-[#f4f3ee]">
                  {live.live_diff}
                </pre>
              )}
            </div>
          )}

          {/* Live Streaming Output Tail (when available) */}
          {live?.live_log_tail && (
            <div className="rounded-xl border border-[#e5e3dc] bg-[#161614] p-3">
              <div className="mb-1.5 flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-[#a8a69e]">
                <Terminal className="h-3 w-3 text-[#86efac]" />
                Live Agent &amp; Verification Output
              </div>
              <pre className="max-h-52 overflow-auto whitespace-pre-wrap break-words font-mono-code text-[10px] leading-relaxed text-[#f4f3ee]">
                {live.live_log_tail}
              </pre>
            </div>
          )}

          {/* Chronological Execution Steps from Automation Context Session */}
          {live?.session && live.session.transcript.length > 0 && (
            <div className="space-y-1.5">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                Execution Timeline ({live.session.transcript.length} steps)
              </div>
              <div className="space-y-1.5 border-l-2 border-[#e5e3dc] pl-3">
                {live.session.transcript.slice(-6).map((t, idx) => (
                  <div key={idx} className="text-[11px]">
                    <span className="font-mono-code text-[10px] text-[#8a877f]">
                      {new Date(t.ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })}
                    </span>{' '}
                    <span className="font-semibold text-[#111110]">{t.summary}</span>
                    {t.detail && <div className="mt-0.5 text-[10px] text-[#57554e]">{t.detail}</div>}
                  </div>
                ))}
              </div>
            </div>
          )}

          {live && live.changed_files.length === 0 && !live.live_log_tail && !ver && isActive && (
            <div className="flex items-center gap-2 text-[11px] text-[#57554e]">
              <CheckCircle2 className="h-3.5 w-3.5 text-[#0e6b44]" />
              {stage === 'verifying'
                ? 'Running verification suite inside the isolated worktree. Updates refresh automatically every 3 seconds.'
                : 'Agent is reading the repository and planning edits inside its isolated worktree. Updates refresh automatically every 3 seconds.'}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
