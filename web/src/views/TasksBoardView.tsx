import { GitBranch, GitCommitHorizontal, KanbanSquare, List, Lock, Play, Plus, Search, Unlock } from 'lucide-react';
import { useMemo, useState } from 'react';
import { api } from '../api';
import { OpenInHarnessPopover } from '../components/OpenInHarnessPopover';
import { TaskDetailDrawer } from '../components/TaskDetailDrawer';
import { ALL_HARNESS_OPTIONS, KpiStrip, PageHeader } from '../components/ui';
import type { FactoryProject, HarnessCatalog, ScopeLock, TaskItem } from '../types';

interface TasksBoardViewProps {
  tasks: TaskItem[];
  locks: ScopeLock[];
  projects?: FactoryProject[];
  catalog?: HarnessCatalog | null;
  activeClient?: string;
  readOnly: boolean;
  selectedTaskId: string | null;
  onSelectTask: (taskId: string | null) => void;
  onRefresh: () => void;
  onNewTask: (parentId?: string, defaultRepo?: string) => void;
  onSelectRun: (runId: string) => void;
  onOpenTrain?: () => void;
}

const COLUMNS: Array<{ key: TaskItem['status'][]; title: string }> = [
  { key: ['planned'], title: 'Planned' },
  { key: ['picked_up', 'in_progress'], title: 'In Progress' },
  { key: ['blocked', 'in_review'], title: 'Blocked / Review' },
  { key: ['done'], title: 'Done' },
];

export function TasksBoardView({
  tasks,
  locks,
  projects = [],
  catalog = null,
  activeClient = '',
  readOnly,
  selectedTaskId,
  onSelectTask,
  onRefresh,
  onNewTask,
  onSelectRun,
  onOpenTrain,
}: TasksBoardViewProps) {
  const [layout, setLayout] = useState<'list' | 'board'>('list');
  const [runner, setRunner] = useState<string>('claude-max');
  const [search, setSearch] = useState('');
  const [repoFilter, setRepoFilter] = useState('');
  const [labelFilter, setLabelFilter] = useState('');
  const [readyOnly, setReadyOnly] = useState(false);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [busyId, setBusyId] = useState<string | null>(null);

  const projectByName = useMemo(() => {
    const m = new Map<string, FactoryProject>();
    projects.forEach((p) => m.set(p.name, p));
    return m;
  }, [projects]);

  const repos = useMemo(() => Array.from(new Set(tasks.map((t) => t.repo))).sort(), [tasks]);
  const allLabels = useMemo(() => Array.from(new Set(tasks.flatMap((t) => t.labels))).sort(), [tasks]);
  const doneIds = useMemo(() => new Set(tasks.filter((t) => t.status === 'done').map((t) => t.id)), [tasks]);

  const visibleTasks = useMemo(() => {
    const q = search.trim().toLowerCase();
    return tasks.filter((t) => {
      if (repoFilter && t.repo !== repoFilter) return false;
      if (labelFilter && !t.labels.includes(labelFilter)) return false;
      if (readyOnly) {
        if (t.status !== 'planned' || t.claimed_by_run_id) return false;
        if (t.depends_on.some((dep) => !doneIds.has(dep))) return false;
      }
      if (q) {
        const hay = `${t.id} ${t.title} ${t.repo} ${t.scope_paths.join(' ')} ${t.labels.join(' ')} ${t.claimed_by_login ?? ''}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [tasks, repoFilter, labelFilter, readyOnly, search, doneIds]);

  const spawnForTask = async (task: TaskItem, runnerOverride?: string) => {
    setBusyId(task.id);
    setError('');
    setNotice('');
    try {
      const run = await api.spawnRun({
        task_id: task.id,
        repo: task.repo,
        title: task.title,
        prompt: task.spec_markdown,
        runner: runnerOverride || task.preferred_harness || runner,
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

  const stackChangeForTask = async (task: TaskItem) => {
    setBusyId('chg-' + task.id);
    setError('');
    setNotice('');
    try {
      const ch = await api.createChange({
        task_id: task.id,
        author_harness: task.preferred_harness || runner,
      });
      setNotice(`Stacked Change ID ${ch.change_id} (${ch.risk_tier.replace('_', ' ')}) for ${task.id}.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to stack change');
    } finally {
      setBusyId(null);
    }
  };

  const markDone = async (taskId: string) => {
    setBusyId(taskId);
    setError('');
    try {
      await api.transitionTask(taskId, 'done', 'Completed via Tasks workspace');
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
      await api.releaseTask(taskId, 'Released from Tasks workspace');
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Release failed');
    } finally {
      setBusyId(null);
    }
  };

  const plannedCount = tasks.filter((t) => t.status === 'planned').length;
  const activeCount = tasks.filter((t) => t.status === 'picked_up' || t.status === 'in_progress').length;
  const reviewCount = tasks.filter((t) => t.status === 'in_review' || t.status === 'blocked').length;
  const doneCount = tasks.filter((t) => t.status === 'done').length;

  return (
    <div className="space-y-5">
      <PageHeader
        eyebrow={activeClient ? `${activeClient} · End-to-End Agentic Backlog` : 'AI-Native Task & Scope-Lock Engine'}
        title="Tasks"
        subtitle={`Atomic MCP scope locks (${locks.length} active), dependency DAGs, multi-harness dispatch (AGY, Claude, Pi, Codex, OpenCode), and direct Merge Train stacking.`}
        actions={
          <>
            <div className="inline-flex rounded-lg border border-[#d4d1c7] bg-white p-0.5">
              <button
                type="button"
                onClick={() => setLayout('list')}
                className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium ${
                  layout === 'list' ? 'bg-[#111110] text-[#faf9f6]' : 'text-[#57554e] hover:text-[#111110]'
                }`}
              >
                <List className="h-3.5 w-3.5" /> List
              </button>
              <button
                type="button"
                onClick={() => setLayout('board')}
                className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium ${
                  layout === 'board' ? 'bg-[#111110] text-[#faf9f6]' : 'text-[#57554e] hover:text-[#111110]'
                }`}
              >
                <KanbanSquare className="h-3.5 w-3.5" /> Board
              </button>
            </div>

            <select
              aria-label="Default spawn runner"
              value={runner}
              onChange={(e) => setRunner(e.target.value)}
              className="rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110]"
            >
              {ALL_HARNESS_OPTIONS.map((h) => (
                <option key={h.id} value={h.id}>
                  {h.short}
                </option>
              ))}
            </select>

            {!readOnly && (
              <button
                type="button"
                onClick={() => onNewTask()}
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
              >
                <Plus className="h-3.5 w-3.5" />
                New Task
              </button>
            )}
          </>
        }
      />

      <KpiStrip
        items={[
          { label: 'Planned Queue', value: plannedCount, caption: 'Ready for atomic worktree claim' },
          { label: 'In Progress', value: activeCount, caption: `${locks.length} active file/module locks`, tone: 'emerald' },
          { label: 'Review / Blocked', value: reviewCount, caption: 'Ready to stack on Merge Train', tone: reviewCount > 0 ? 'amber' : 'default' },
          { label: 'Shipped', value: doneCount, caption: `${tasks.length} total scoped tasks` },
        ]}
      />

      {notice && (
        <div className="flex items-center justify-between gap-2 rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-3.5 py-2 text-xs text-[#0e6b44]">
          <span>{notice}</span>
          {onOpenTrain && (
            <button type="button" onClick={onOpenTrain} className="font-semibold underline">
              Open Merge Train
            </button>
          )}
        </div>
      )}

      {/* Filter Toolbar */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-[#8a877f]" />
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter by ID, title, repo, or locked path..."
            className="w-full rounded-lg border border-[#d4d1c7] bg-white py-1.5 pr-3 pl-8 text-xs text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:outline-none"
          />
        </div>

        <select
          aria-label="Filter by repository"
          value={repoFilter}
          onChange={(e) => setRepoFilter(e.target.value)}
          className="rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#57554e]"
        >
          <option value="">All repos</option>
          {repos.map((r) => (
            <option key={r} value={r}>
              {r}
            </option>
          ))}
        </select>

        <button
          type="button"
          onClick={() => setReadyOnly((v) => !v)}
          className={`min-h-[38px] rounded-lg border px-2.5 py-1.5 text-xs font-medium transition sm:min-h-0 ${
            readyOnly
              ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
              : 'border-[#d4d1c7] bg-white text-[#57554e] hover:border-[#111110]'
          }`}
        >
          Ready only
        </button>
      </div>

      {/* Subtle label chips */}
      {allLabels.length > 0 && (
        <div className="flex items-center gap-1.5 overflow-x-auto pb-0.5">
          <button
            type="button"
            onClick={() => setLabelFilter('')}
            className={`shrink-0 rounded-md border px-2 py-0.5 text-[11px] font-medium ${
              labelFilter === ''
                ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#d4d1c7]'
            }`}
          >
            All ({tasks.length})
          </button>
          {allLabels.map((lbl) => (
            <button
              key={lbl}
              type="button"
              onClick={() => setLabelFilter(lbl === labelFilter ? '' : lbl)}
              className={`shrink-0 rounded-md border px-2 py-0.5 text-[11px] font-medium ${
                labelFilter === lbl
                  ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                  : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#d4d1c7]'
              }`}
            >
              {lbl}
            </button>
          ))}
        </div>
      )}

      {error && (
        <div
          role="alert"
          className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2.5 text-xs font-medium text-[#b91c1c]"
        >
          {error}
        </div>
      )}

      {/* Compact Linear-Style List View */}
      {layout === 'list' ? (
        <div className="overflow-visible rounded-xl border border-[#e5e3dc] bg-white">
          <div className="hidden grid-cols-[90px_1fr_210px_135px_220px] gap-3 rounded-t-xl border-b border-[#e5e3dc] bg-[#f3f2ec] px-4 py-2 text-[11px] font-semibold uppercase tracking-wider text-[#8a877f] lg:grid">
            <span>ID</span>
            <span>Task &amp; Labels</span>
            <span>Scope Locks</span>
            <span>Status / Owner</span>
            <span className="text-right">Action &amp; Tooling</span>
          </div>

          <div className="divide-y divide-[#e5e3dc]">
            {visibleTasks.map((t) => (
              <div
                key={t.id}
                className="grid grid-cols-1 items-center gap-2.5 px-4 py-3 transition hover:bg-[#faf9f6] lg:grid-cols-[90px_1fr_210px_135px_220px]"
              >
                <div className="flex items-center justify-between lg:block">
                  <button
                    type="button"
                    onClick={() => onSelectTask(t.id)}
                    className="font-mono-code text-xs font-semibold text-[#111110] hover:underline"
                  >
                    {t.id}
                  </button>
                  <span className="font-mono-code text-[11px] text-[#8a877f] lg:hidden">{t.repo}</span>
                </div>

                <div className="min-w-0">
                  <button
                    type="button"
                    onClick={() => onSelectTask(t.id)}
                    className="block truncate text-left text-sm font-medium text-[#111110] hover:underline"
                  >
                    {t.title}
                  </button>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5">
                    <span className="font-mono-code hidden text-[11px] text-[#8a877f] lg:inline">
                      {t.repo}
                    </span>
                    <span className="font-mono-code text-[10px] font-medium text-[#8a877f]">P{t.priority}</span>
                    {t.github_issue_number ? (
                      t.github_issue_url ? (
                        <a
                          href={t.github_issue_url}
                          target="_blank"
                          rel="noreferrer"
                          className="font-mono-code rounded border border-[#d4d1c7] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
                        >
                          GH #{t.github_issue_number}
                        </a>
                      ) : (
                        <span className="font-mono-code rounded border border-[#d4d1c7] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#111110]">
                          GH #{t.github_issue_number}
                        </span>
                      )
                    ) : null}
                    {t.adr_ids && t.adr_ids.length > 0 && (
                      <span className="font-mono-code rounded border border-[#bbf7d0] bg-[#ecfdf5] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                        {t.adr_ids.length} ADR{t.adr_ids.length > 1 ? 's' : ''}
                      </span>
                    )}
                    {t.depends_on.length > 0 && (
                      <span className="font-mono-code text-[10px] text-[#9a4d09]">
                        after {t.depends_on.join(', ')}
                      </span>
                    )}
                    {t.labels.slice(0, 4).map((lbl) => (
                      <span
                        key={lbl}
                        className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${labelPillClass(lbl)}`}
                      >
                        {lbl}
                      </span>
                    ))}
                  </div>
                </div>

                <div className="flex min-w-0 flex-wrap gap-1">
                  {t.scope_paths.length > 0 ? (
                    t.scope_paths.map((sp) => (
                      <span
                        key={sp}
                        title={sp}
                        className="font-mono-code inline-flex max-w-full items-center gap-1 overflow-hidden rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]"
                      >
                        <Lock className="h-2.5 w-2.5 shrink-0 text-[#b45309]" />
                        <span className="truncate">{formatScopeShort(sp, t.repo)}</span>
                      </span>
                    ))
                  ) : (
                    <span className="text-[11px] text-[#8a877f]">—</span>
                  )}
                </div>

                <div className="min-w-0 text-xs">
                  <div className="inline-flex items-center gap-1.5 font-medium text-[#111110]">
                    <span className={`h-1.5 w-1.5 rounded-full ${statusDotClass(t.status)}`} />
                    <span>{t.status.replace('_', ' ')}</span>
                  </div>
                  {t.claimed_by_login && (
                    <div
                      title={t.claimed_by_login}
                      className="truncate text-[11px] text-[#8a877f]"
                    >
                      {formatOwnerHandle(t.claimed_by_login)}
                    </div>
                  )}
                </div>

                <div className="flex flex-wrap items-center justify-start gap-1.5 lg:justify-end">
                  {!readOnly && t.status === 'planned' && (
                    <button
                      type="button"
                      disabled={busyId === t.id}
                      onClick={() => spawnForTask(t)}
                      className="inline-flex min-h-[34px] items-center gap-1 whitespace-nowrap rounded-md bg-[#111110] px-2.5 py-1 text-[11px] font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                    >
                      <Play className="h-3 w-3" /> Spawn Agent
                    </button>
                  )}
                  {t.claimed_by_run_id && (
                    <button
                      type="button"
                      onClick={() => onSelectRun(t.claimed_by_run_id!)}
                      className="inline-flex min-h-[34px] items-center gap-1 whitespace-nowrap rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[11px] font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
                    >
                      <GitBranch className="h-3 w-3" /> Run
                    </button>
                  )}
                  {!readOnly && t.status !== 'done' && (
                    <button
                      type="button"
                      disabled={busyId === 'chg-' + t.id}
                      onClick={() => void stackChangeForTask(t)}
                      title="Create stacked Change ID on Merge Train"
                      className="inline-flex min-h-[34px] items-center gap-1 whitespace-nowrap rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] sm:min-h-0"
                    >
                      <GitCommitHorizontal className="h-3 w-3" /> Stack
                    </button>
                  )}
                  {!readOnly && t.status !== 'planned' && t.status !== 'done' && (
                    <button
                      type="button"
                      disabled={busyId === t.id}
                      onClick={() => markDone(t.id)}
                      className="min-h-[34px] whitespace-nowrap rounded-md border border-[#bbf7d0] bg-[#ecfdf5] px-2 py-1 text-[11px] font-medium text-[#0e6b44] hover:bg-[#d1fae5] sm:min-h-0"
                    >
                      Done
                    </button>
                  )}
                  <OpenInHarnessPopover
                    compact
                    label="AGY"
                    catalog={catalog}
                    repo={t.repo}
                    workdir={projectByName.get(t.repo)?.local_path}
                    taskId={t.id}
                    runId={t.claimed_by_run_id}
                    title={t.title}
                    promptBrief={t.spec_markdown}
                    onDispatchManaged={!readOnly && t.status === 'planned' ? (rId) => void spawnForTask(t, rId) : undefined}
                  />
                </div>
              </div>
            ))}

            {visibleTasks.length === 0 && (
              <div className="bg-paper-dots px-6 py-12 text-center text-xs text-[#8a877f]">
                No tasks match the current filters.
              </div>
            )}
          </div>
        </div>
      ) : (
        /* 4-Column Board View */
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-4">
          {COLUMNS.map((col) => {
            const colTasks = visibleTasks.filter((t) => col.key.includes(t.status));
            return (
              <div
                key={col.title}
                className="flex flex-col rounded-xl border border-[#e5e3dc] bg-[#f3f2ec]/60 p-2.5"
              >
                <div className="mb-2.5 flex items-center justify-between px-1">
                  <span className="text-[11px] font-semibold uppercase tracking-wider text-[#57554e]">
                    {col.title}
                  </span>
                  <span className="tabular-nums rounded border border-[#e5e3dc] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#8a877f]">
                    {colTasks.length}
                  </span>
                </div>

                <div className="space-y-2">
                  {colTasks.map((t) => (
                    <div
                      key={t.id}
                      className="rounded-lg border border-[#e5e3dc] bg-white p-3 transition hover:border-[#111110]"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => onSelectTask(t.id)}
                          className="font-mono-code text-[11px] font-semibold text-[#111110] hover:underline"
                        >
                          {t.id}
                        </button>
                        <span className="font-mono-code truncate text-[10px] text-[#8a877f]">{t.repo}</span>
                      </div>
                      <button
                        type="button"
                        onClick={() => onSelectTask(t.id)}
                        className="mt-1 block text-left text-sm font-medium text-[#111110] hover:underline"
                      >
                        {t.title}
                      </button>

                      <div className="mt-2 flex flex-wrap gap-1">
                        {t.labels.map((lbl) => (
                          <span
                            key={lbl}
                            className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${labelPillClass(lbl)}`}
                          >
                            {lbl}
                          </span>
                        ))}
                      </div>

                      {t.scope_paths.length > 0 && (
                        <div className="mt-2 flex min-w-0 flex-wrap gap-1">
                          {t.scope_paths.map((sp) => (
                            <span
                              key={sp}
                              title={sp}
                              className="font-mono-code inline-flex max-w-full items-center gap-1 overflow-hidden rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]"
                            >
                              <Lock className="h-2.5 w-2.5 shrink-0 text-[#b45309]" />
                              <span className="truncate">{formatScopeShort(sp, t.repo)}</span>
                            </span>
                          ))}
                        </div>
                      )}

                      {!readOnly && (
                        <div className="mt-2.5 flex flex-wrap gap-1.5 border-t border-[#e5e3dc] pt-2">
                          {t.status === 'planned' && (
                            <button
                              type="button"
                              disabled={busyId === t.id}
                              onClick={() => spawnForTask(t)}
                              className="inline-flex flex-1 items-center justify-center gap-1 rounded-md bg-[#111110] px-2.5 py-1.5 text-[11px] font-medium text-[#faf9f6] hover:bg-[#2a2a28]"
                            >
                              <Play className="h-3 w-3" /> Spawn Agent
                            </button>
                          )}
                          {t.status !== 'planned' && t.status !== 'done' && (
                            <>
                              <button
                                type="button"
                                disabled={busyId === t.id}
                                onClick={() => markDone(t.id)}
                                className="flex-1 rounded-md border border-[#bbf7d0] bg-[#ecfdf5] px-2 py-1 text-[11px] font-medium text-[#0e6b44]"
                              >
                                Done
                              </button>
                              <button
                                type="button"
                                disabled={busyId === t.id}
                                onClick={() => release(t.id)}
                                className="inline-flex items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[11px] text-[#57554e]"
                              >
                                <Unlock className="h-3 w-3" /> Release
                              </button>
                            </>
                          )}
                        </div>
                      )}
                    </div>
                  ))}
                  {colTasks.length === 0 && (
                    <p className="py-5 text-center text-[11px] text-[#8a877f]">Empty</p>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {selectedTaskId && (
        <TaskDetailDrawer
          taskId={selectedTaskId}
          readOnly={readOnly}
          onClose={() => onSelectTask(null)}
          onRefresh={onRefresh}
          onSelectRun={onSelectRun}
          onSelectTask={(id) => onSelectTask(id)}
          onAddSubtask={(parentId, repo) => {
            onSelectTask(null);
            onNewTask(parentId, repo);
          }}
        />
      )}
    </div>
  );
}

function formatScopeShort(sp: string, repo: string): string {
  const prefix = `${repo}:`;
  return sp.startsWith(prefix) ? sp.slice(prefix.length) : sp;
}

function formatOwnerHandle(login: string): string {
  const idx = login.indexOf('@');
  return idx > 0 ? `@${login.slice(0, idx)}` : login;
}

function statusDotClass(status: TaskItem['status']): string {
  switch (status) {
    case 'done':
      return 'bg-[#10b981]';
    case 'blocked':
      return 'bg-[#d9481e]';
    case 'in_progress':
    case 'picked_up':
      return 'bg-[#d97706]';
    case 'in_review':
      return 'bg-[#1d4ed8]';
    default:
      return 'bg-[#a8a59d]';
  }
}

function labelPillClass(lbl: string): string {
  if (lbl === 'blocked' || lbl === 'needs-human' || lbl === 'scope-drift' || lbl === 'stale-claim') {
    return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
  }
  if (lbl === 'done') return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
  if (lbl === 'picked-up' || lbl === 'in-progress') return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
  if (lbl === 'runner:claude-max') return 'border-[#d4d1c7] bg-[#f3f2ec] text-[#111110]';
  if (lbl === 'runner:gemini-ultra') return 'border-[#bfdbfe] bg-[#eff6ff] text-[#1d4ed8]';
  return 'border-[#e5e3dc] bg-[#faf9f6] text-[#57554e]';
}
