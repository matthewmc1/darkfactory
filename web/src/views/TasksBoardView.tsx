import { GitBranch, Lock, Play, Plus, Unlock } from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import type { ScopeLock, TaskItem } from '../types';

interface TasksBoardViewProps {
  tasks: TaskItem[];
  locks: ScopeLock[];
  readOnly: boolean;
  onRefresh: () => void;
  onNewTask: () => void;
  onSelectRun: (runId: string) => void;
}

const COLUMNS: Array<{ key: TaskItem['status'][]; title: string }> = [
  { key: ['planned'], title: 'Planned' },
  { key: ['picked_up', 'in_progress'], title: 'Picked Up / In Progress' },
  { key: ['blocked', 'in_review'], title: 'Blocked / Review' },
  { key: ['done'], title: 'Done' },
];

export function TasksBoardView({
  tasks,
  locks,
  readOnly,
  onRefresh,
  onNewTask,
  onSelectRun,
}: TasksBoardViewProps) {
  const [runner, setRunner] = useState<'claude-max' | 'gemini-ultra'>('claude-max');
  const [filterLabel, setFilterLabel] = useState('');
  const [error, setError] = useState('');
  const [busyId, setBusyId] = useState<string | null>(null);

  const visibleTasks = filterLabel
    ? tasks.filter((t) => t.labels.includes(filterLabel))
    : tasks;

  const allLabels = Array.from(new Set(tasks.flatMap((t) => t.labels))).sort();

  const spawnForTask = async (task: TaskItem) => {
    setBusyId(task.id);
    setError('');
    try {
      const run = await api.spawnRun({
        task_id: task.id,
        repo: task.repo,
        title: task.title,
        prompt: task.spec_markdown,
        runner,
        simulate_only: true,
      });
      onRefresh();
      onSelectRun(run.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Claim conflict or launch error');
    } finally {
      setBusyId(null);
    }
  };

  const markDone = async (taskId: string) => {
    setBusyId(taskId);
    setError('');
    try {
      await api.transitionTask(taskId, 'done', 'Completed via Tasks Board');
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Transition failed');
    } finally {
      setBusyId(null);
    }
  };

  const release = async (taskId: string) => {
    setBusyId(taskId);
    setError('');
    try {
      await api.releaseTask(taskId, 'Released from Tasks Board');
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Release failed');
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold tracking-tight">Shared AI-Native Task Board</h1>
          <p className="text-xs text-slate-400">
            Host-wide atomic claims, file/module scope locks ({locks.length} active), and DAG dependencies.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            aria-label="Default spawn runner"
            value={runner}
            onChange={(e) => setRunner(e.target.value as 'claude-max' | 'gemini-ultra')}
            className="rounded-lg border border-[#2c3547] bg-[#12161f] px-2.5 py-1.5 text-xs text-slate-200"
          >
            <option value="claude-max">Spawn with Claude Max</option>
            <option value="gemini-ultra">Spawn with Gemini Ultra</option>
          </select>
          {!readOnly && (
            <button
              type="button"
              onClick={onNewTask}
              className="flex items-center gap-1.5 rounded-lg bg-indigo-500 px-3 py-1.5 text-xs font-semibold text-white hover:bg-indigo-400"
            >
              <Plus className="h-3.5 w-3.5" />
              New Task
            </button>
          )}
        </div>
      </div>

      {/* Label filter pills */}
      {allLabels.length > 0 && (
        <div className="flex items-center gap-1.5 overflow-x-auto pb-1">
          <button
            type="button"
            onClick={() => setFilterLabel('')}
            className={`shrink-0 rounded-full px-2.5 py-1 text-[11px] font-medium ${
              filterLabel === ''
                ? 'bg-indigo-500/25 text-indigo-200 ring-1 ring-indigo-400/50'
                : 'bg-[#12161f] text-slate-400'
            }`}
          >
            All ({tasks.length})
          </button>
          {allLabels.map((lbl) => (
            <button
              key={lbl}
              type="button"
              onClick={() => setFilterLabel(lbl === filterLabel ? '' : lbl)}
              className={`shrink-0 rounded-full px-2.5 py-1 text-[11px] font-medium ${
                filterLabel === lbl
                  ? 'bg-indigo-500/25 text-indigo-200 ring-1 ring-indigo-400/50'
                  : 'bg-[#12161f] text-slate-400 hover:text-slate-200'
              }`}
            >
              {lbl}
            </button>
          ))}
        </div>
      )}

      {error && (
        <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-200">
          {error}
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-4">
        {COLUMNS.map((col) => {
          const colTasks = visibleTasks.filter((t) => col.key.includes(t.status));
          return (
            <div
              key={col.title}
              className="flex flex-col rounded-2xl border border-[#242b3a] bg-[#12161f]/70 p-3"
            >
              <div className="mb-3 flex items-center justify-between px-1">
                <span className="text-xs font-semibold uppercase tracking-wider text-slate-300">
                  {col.title}
                </span>
                <span className="rounded-full bg-[#1a202d] px-2 py-0.5 text-[11px] text-slate-400">
                  {colTasks.length}
                </span>
              </div>

              <div className="space-y-2.5">
                {colTasks.map((t) => (
                  <div
                    key={t.id}
                    className="rounded-xl border border-[#262f40] bg-[#161b26] p-3 transition hover:border-indigo-500/40"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-mono-code text-[11px] font-semibold text-indigo-300">
                        {t.id}
                      </span>
                      <span className="font-mono-code text-[10px] text-slate-400">{t.repo}</span>
                    </div>

                    <h3 className="mt-1 text-sm font-medium text-white">{t.title}</h3>

                    {/* Labels */}
                    <div className="mt-2 flex flex-wrap gap-1">
                      {t.labels.map((lbl) => (
                        <span
                          key={lbl}
                          className={`rounded-md px-1.5 py-0.5 text-[10px] font-medium ${labelStyle(lbl)}`}
                        >
                          {lbl}
                        </span>
                      ))}
                    </div>

                    {/* Scope locks / declared globs */}
                    {t.scope_paths.length > 0 && (
                      <div className="mt-2 flex flex-wrap gap-1">
                        {t.scope_paths.map((sp) => (
                          <span
                            key={sp}
                            className="font-mono-code inline-flex max-w-full items-start gap-1 break-all rounded bg-[#0b0d11] px-1.5 py-0.5 text-[10px] text-slate-300"
                          >
                            <Lock className="mt-0.5 h-2.5 w-2.5 shrink-0 text-amber-400" />
                            <span>{sp}</span>
                          </span>
                        ))}
                      </div>
                    )}

                    {/* Dependencies */}
                    {t.depends_on.length > 0 && (
                      <p className="mt-1.5 text-[11px] text-slate-400">
                        Depends on: <span className="font-mono-code text-slate-200">{t.depends_on.join(', ')}</span>
                      </p>
                    )}

                    {/* Lease / Claim Info */}
                    {t.claimed_by_login && (
                      <div className="mt-2 flex items-center justify-between text-[11px] text-slate-400">
                        <span className="truncate">Held by {t.claimed_by_login}</span>
                        {t.claimed_by_run_id && (
                          <button
                            type="button"
                            onClick={() => onSelectRun(t.claimed_by_run_id!)}
                            className="inline-flex items-center gap-1 text-indigo-300 hover:underline"
                          >
                            <GitBranch className="h-3 w-3" />
                            Run
                          </button>
                        )}
                      </div>
                    )}

                    {!readOnly && (
                      <div className="mt-2.5 flex flex-wrap gap-1.5 border-t border-[#242b3a] pt-2">
                        {t.status === 'planned' && (
                          <button
                            type="button"
                            disabled={busyId === t.id}
                            onClick={() => spawnForTask(t)}
                            className="inline-flex flex-1 items-center justify-center gap-1 rounded-lg bg-indigo-500/20 px-2.5 py-1.5 text-[11px] font-semibold text-indigo-200 hover:bg-indigo-500/30"
                          >
                            <Play className="h-3 w-3" />
                            Spawn Agent
                          </button>
                        )}
                        {t.status !== 'planned' && t.status !== 'done' && (
                          <>
                            <button
                              type="button"
                              disabled={busyId === t.id}
                              onClick={() => markDone(t.id)}
                              className="flex-1 rounded-lg bg-emerald-500/20 px-2 py-1 text-[11px] font-semibold text-emerald-200 hover:bg-emerald-500/30"
                            >
                              Mark Done
                            </button>
                            <button
                              type="button"
                              disabled={busyId === t.id}
                              onClick={() => release(t.id)}
                              className="inline-flex items-center gap-1 rounded-lg border border-[#2c3547] px-2 py-1 text-[11px] text-slate-300 hover:bg-[#1f2636]"
                            >
                              <Unlock className="h-3 w-3" />
                              Release
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </div>
                ))}

                {colTasks.length === 0 && (
                  <p className="py-4 text-center text-xs text-slate-500">No tasks</p>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function labelStyle(lbl: string): string {
  if (lbl === 'blocked' || lbl === 'needs-human' || lbl === 'scope-drift' || lbl === 'stale-claim') {
    return 'bg-rose-500/20 text-rose-200';
  }
  if (lbl === 'done') return 'bg-emerald-500/20 text-emerald-200';
  if (lbl === 'picked-up' || lbl === 'in-progress') return 'bg-amber-500/20 text-amber-200';
  if (lbl === 'runner:claude-max') return 'bg-indigo-500/20 text-indigo-200';
  if (lbl === 'runner:gemini-ultra') return 'bg-cyan-500/20 text-cyan-200';
  return 'bg-[#222a3a] text-slate-300';
}
