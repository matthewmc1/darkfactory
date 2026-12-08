import {
  AlertTriangle,
  Cpu,
  GitBranch,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Search,
} from 'lucide-react';
import { useMemo, useState } from 'react';
import { api } from '../api';
import type { Run } from '../types';

interface Props {
  runs: Run[];
  readOnly: boolean;
  onSelectRun: (runId: string) => void;
  onNewRun: () => void;
  onRefresh: () => void;
}

type StatusBucket = 'all' | 'active' | 'attention' | 'paused' | 'stopped';

function matchesBucket(run: Run, bucket: StatusBucket): boolean {
  switch (bucket) {
    case 'active':
      return run.state === 'working' || run.state === 'starting' || run.state === 'queued';
    case 'attention':
      return (
        run.state === 'blocked_approval' ||
        run.state === 'blocked_input' ||
        run.state === 'rate_limited_all' ||
        run.state === 'failing_over'
      );
    case 'paused':
      return run.state === 'paused' || run.state === 'idle';
    case 'stopped':
      return run.state === 'completed' || run.state === 'failed' || run.state === 'stopped';
    default:
      return true;
  }
}

export function SessionsView({ runs, readOnly, onSelectRun, onNewRun, onRefresh }: Props) {
  const [search, setSearch] = useState('');
  const [bucket, setBucket] = useState<StatusBucket>('all');
  const [runnerFilter, setRunnerFilter] = useState<string>('');
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState('');

  const counts = useMemo(
    () => ({
      all: runs.length,
      active: runs.filter((r) => matchesBucket(r, 'active')).length,
      attention: runs.filter((r) => matchesBucket(r, 'attention')).length,
      paused: runs.filter((r) => matchesBucket(r, 'paused')).length,
      stopped: runs.filter((r) => matchesBucket(r, 'stopped')).length,
      claude: runs.filter((r) => r.active_runner === 'claude-max').length,
      gemini: runs.filter((r) => r.active_runner === 'gemini-ultra').length,
    }),
    [runs],
  );

  const visibleRuns = useMemo(() => {
    const q = search.trim().toLowerCase();
    return runs.filter((run) => {
      if (!matchesBucket(run, bucket)) return false;
      if (runnerFilter && run.active_runner !== runnerFilter) return false;
      if (q) {
        const hay = `${run.id} ${run.title} ${run.repo} ${run.branch} ${run.task_id ?? ''} ${run.active_runner} ${run.state}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [runs, bucket, runnerFilter, search]);

  const togglePauseResume = async (e: React.MouseEvent, run: Run) => {
    e.stopPropagation();
    setBusyId(run.id);
    setError('');
    try {
      if (run.state === 'paused' || run.state === 'blocked_approval') {
        await api.resumeRun(run.id);
      } else {
        await api.interruptRun(run.id);
      }
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Session action failed');
    } finally {
      setBusyId(null);
    }
  };

  const quickSwitch = async (e: React.MouseEvent, run: Run) => {
    e.stopPropagation();
    setBusyId(run.id);
    setError('');
    try {
      const target = run.active_runner === 'claude-max' ? 'gemini-ultra' : 'claude-max';
      await api.switchModel(run.id, target);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Model switch failed');
    } finally {
      setBusyId(null);
    }
  };

  const bucketPills: Array<{ key: StatusBucket; label: string; count: number }> = [
    { key: 'all', label: 'All', count: counts.all },
    { key: 'active', label: 'Active', count: counts.active },
    { key: 'attention', label: 'Attention', count: counts.attention },
    { key: 'paused', label: 'Paused', count: counts.paused },
    { key: 'stopped', label: 'Stopped', count: counts.stopped },
  ];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3 border-b border-[#e5e3dc] pb-4">
        <div>
          <h1 className="text-xl font-semibold tracking-[-0.03em] text-[#111110]">Sessions</h1>
          <p className="mt-0.5 text-xs text-[#57554e]">
            Persistent herdr-core &amp; tmux worktree runs with automatic Claude Pro Max ↔ Gemini Ultra failover.
          </p>
        </div>
        {!readOnly && (
          <button
            type="button"
            onClick={onNewRun}
            className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
          >
            <Plus className="h-3.5 w-3.5" />
            New Run
          </button>
        )}
      </div>

      {/* Telemetry Summary Strip */}
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
            Running
          </div>
          <div className="tabular-nums mt-1 flex items-center gap-1.5 text-lg font-semibold text-[#111110]">
            <span className="h-2 w-2 rounded-full bg-[#10b981]" />
            {counts.active}
          </div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
            Needs Attention
          </div>
          <div className="tabular-nums mt-1 flex items-center gap-1.5 text-lg font-semibold text-[#111110]">
            <span className={`h-2 w-2 rounded-full ${counts.attention > 0 ? 'bg-[#d9481e]' : 'bg-[#d4d1c7]'}`} />
            {counts.attention}
          </div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
            Claude Pro Max
          </div>
          <div className="tabular-nums mt-1 text-lg font-semibold text-[#111110]">{counts.claude}</div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
            Gemini Ultra
          </div>
          <div className="tabular-nums mt-1 text-lg font-semibold text-[#1d4ed8]">{counts.gemini}</div>
        </div>
      </div>

      {/* Search & Filter Controls */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-[#8a877f]" />
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter sessions by title, repo, branch, or task ID..."
            className="w-full rounded-lg border border-[#d4d1c7] bg-white py-1.5 pr-3 pl-8 text-xs text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:outline-none"
          />
        </div>
        <select
          aria-label="Filter by model runner"
          value={runnerFilter}
          onChange={(e) => setRunnerFilter(e.target.value)}
          className="min-h-[38px] rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#57554e] sm:min-h-0"
        >
          <option value="">All runners</option>
          <option value="claude-max">Claude Pro Max</option>
          <option value="gemini-ultra">Gemini Ultra</option>
        </select>
      </div>

      <div className="flex items-center gap-1.5 overflow-x-auto pb-0.5">
        {bucketPills.map((p) => (
          <button
            key={p.key}
            type="button"
            onClick={() => setBucket(p.key)}
            className={`shrink-0 rounded-md border px-2.5 py-1 text-[11px] font-medium transition ${
              bucket === p.key
                ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#d4d1c7]'
            }`}
          >
            {p.label} ({p.count})
          </button>
        ))}
      </div>

      {error && (
        <div
          role="alert"
          className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2.5 text-xs font-medium text-[#b91c1c]"
        >
          {error}
        </div>
      )}

      {/* Sessions Table/List */}
      <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
        {visibleRuns.map((run) => {
          const canResume = run.state === 'paused' || run.state === 'blocked_approval';
          const isStopped = run.state === 'stopped' || run.state === 'completed' || run.state === 'failed';
          return (
            <div
              key={run.id}
              role="button"
              tabIndex={0}
              onClick={() => onSelectRun(run.id)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onSelectRun(run.id);
                }
              }}
              className="flex cursor-pointer flex-col justify-between gap-3 px-4 py-3.5 text-left transition hover:bg-[#faf9f6] lg:flex-row lg:items-center"
            >
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={`h-2 w-2 shrink-0 rounded-full ${
                      run.state === 'working'
                        ? 'bg-[#10b981]'
                        : run.state === 'blocked_approval' || run.state === 'blocked_input'
                          ? 'bg-[#d9481e]'
                          : run.state === 'rate_limited_all'
                            ? 'bg-[#dc2626]'
                            : 'bg-[#a8a59d]'
                    }`}
                  />
                  <span className="truncate text-sm font-semibold text-[#111110]">{run.title}</span>
                  {run.task_id && (
                    <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] font-medium text-[#57554e]">
                      {run.task_id}
                    </span>
                  )}
                  {run.state === 'rate_limited_all' && (
                    <span className="inline-flex items-center gap-1 rounded border border-[#fecaca] bg-[#fef2f2] px-1.5 py-0.5 text-[10px] font-medium text-[#b91c1c]">
                      <AlertTriangle className="h-2.5 w-2.5" /> Circuit Breaker
                    </span>
                  )}
                </div>
                <div className="font-mono-code mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] text-[#8a877f]">
                  <span className="inline-flex items-center gap-1 text-[#57554e]">
                    <GitBranch className="h-3 w-3 text-[#8a877f]" />
                    {run.repo} @ {run.branch}
                  </span>
                  <span>·</span>
                  <span>{run.backend}</span>
                  <span>·</span>
                  <span>port {run.port_base}</span>
                  <span>·</span>
                  <span>{run.id}</span>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <span
                  className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium ${
                    run.active_runner === 'claude-max'
                      ? 'border-[#d4d1c7] bg-[#f3f2ec] text-[#111110]'
                      : 'border-[#bfdbfe] bg-[#eff6ff] text-[#1d4ed8]'
                  }`}
                >
                  <Cpu className="h-3 w-3" />
                  {run.active_runner}
                </span>
                <span className="rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 text-[11px] text-[#57554e]">
                  {run.state.replace(/_/g, ' ')}
                </span>

                {!readOnly && !isStopped && (
                  <div className="flex items-center gap-1.5">
                    <button
                      type="button"
                      disabled={busyId === run.id}
                      onClick={(e) => void togglePauseResume(e, run)}
                      title={canResume ? 'Resume session' : 'Pause session'}
                      className="inline-flex min-h-[38px] items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
                    >
                      {canResume ? <Play className="h-3 w-3" /> : <Pause className="h-3 w-3" />}
                      {canResume ? 'Resume' : 'Pause'}
                    </button>
                    <button
                      type="button"
                      disabled={busyId === run.id}
                      onClick={(e) => void quickSwitch(e, run)}
                      title="Switch model runner"
                      className="inline-flex min-h-[38px] items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[11px] font-medium text-[#57554e] hover:bg-[#f3f2ec] hover:text-[#111110] disabled:opacity-50 sm:min-h-0"
                    >
                      <RefreshCw className="h-3 w-3" />
                      Switch
                    </button>
                  </div>
                )}
              </div>
            </div>
          );
        })}

        {visibleRuns.length === 0 && (
          <div className="bg-paper-dots px-6 py-12 text-center text-xs text-[#8a877f]">
            {runs.length === 0
              ? 'No agent sessions yet. Launch a run or spawn one directly from the Tasks tab.'
              : 'No sessions match the current search and status filters.'}
          </div>
        )}
      </div>
    </div>
  );
}
