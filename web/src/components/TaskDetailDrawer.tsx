import {
  CheckCircle2,
  GitBranch,
  Lock,
  MessageSquare,
  Play,
  Plus,
  Save,
  Trash2,
  Unlock,
  X,
} from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api } from '../api';
import type { TaskActivityEntry, TaskItem } from '../types';

interface TaskDetailDrawerProps {
  taskId: string;
  readOnly: boolean;
  onClose: () => void;
  onRefresh: () => void;
  onSelectRun: (runId: string) => void;
  onSelectTask: (taskId: string) => void;
  onAddSubtask: (parentId: string, repo: string) => void;
}

export function TaskDetailDrawer({
  taskId,
  readOnly,
  onClose,
  onRefresh,
  onSelectRun,
  onSelectTask,
  onAddSubtask,
}: TaskDetailDrawerProps) {
  const [task, setTask] = useState<TaskItem | null>(null);
  const [activity, setActivity] = useState<TaskActivityEntry[]>([]);
  const [subtasks, setSubtasks] = useState<TaskItem[]>([]);
  const [editing, setEditing] = useState(false);

  const [title, setTitle] = useState('');
  const [spec, setSpec] = useState('');
  const [priority, setPriority] = useState(2);
  const [labelsInput, setLabelsInput] = useState('');
  const [scopesInput, setScopesInput] = useState('');
  const [depsInput, setDepsInput] = useState('');
  const [comment, setComment] = useState('');
  const [runner, setRunner] = useState<'claude-max' | 'gemini-ultra'>('claude-max');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const load = async () => {
    try {
      const [t, act, subs] = await Promise.all([
        api.getTask(taskId),
        api.taskActivity(taskId),
        api.listSubtasks(taskId),
      ]);
      setTask(t);
      setActivity(act);
      setSubtasks(subs);
      setTitle(t.title);
      setSpec(t.spec_markdown);
      setPriority(t.priority);
      setLabelsInput(t.labels.join(', '));
      setScopesInput(t.scope_paths.join(', '));
      setDepsInput(t.depends_on.join(', '));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load task');
    }
  };

  useEffect(() => {
    setEditing(false);
    setError('');
    setNotice('');
    void load();
  }, [taskId]);

  const handleSave = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      await api.updateTask(taskId, {
        title: title.trim(),
        spec_markdown: spec,
        priority,
        labels: labelsInput.split(',').map((s) => s.trim()).filter(Boolean),
        scope_paths: scopesInput.split(',').map((s) => s.trim()).filter(Boolean),
        depends_on: depsInput.split(',').map((s) => s.trim()).filter(Boolean),
        update_labels: true,
        update_scopes: true,
        update_deps: true,
      });
      setEditing(false);
      setNotice('Saved task specification and constraints.');
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Save failed');
    } finally {
      setBusy(false);
    }
  };

  const handleComment = async (e: FormEvent) => {
    e.preventDefault();
    if (!comment.trim()) return;
    setBusy(true);
    setError('');
    try {
      await api.addTaskComment(taskId, comment.trim());
      setComment('');
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Comment failed');
    } finally {
      setBusy(false);
    }
  };

  const handleSpawn = async () => {
    if (!task) return;
    setBusy(true);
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
      onClose();
      onSelectRun(run.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Claim rejected');
    } finally {
      setBusy(false);
    }
  };

  const handleTransition = async (status: TaskItem['status']) => {
    setBusy(true);
    setError('');
    try {
      await api.transitionTask(taskId, status, `Moved to ${status}`);
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Transition failed');
    } finally {
      setBusy(false);
    }
  };

  const handleRelease = async () => {
    setBusy(true);
    setError('');
    try {
      await api.releaseTask(taskId, 'Lease released from task inspector');
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Release failed');
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async () => {
    setBusy(true);
    setError('');
    try {
      await api.deleteTask(taskId);
      onRefresh();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Delete failed');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end bg-[#111110]/20 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        className="flex h-full w-full max-w-xl flex-col border-l border-[#e5e3dc] bg-white shadow-[-12px_0_40px_rgba(17,17,16,0.08)]"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between border-b border-[#e5e3dc] bg-[#faf9f6] px-5 py-3.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono-code text-xs font-semibold text-[#111110]">{taskId}</span>
            {task && (
              <span className="font-mono-code text-xs text-[#8a877f]">· {task.repo}</span>
            )}
            {task?.github_issue_number ? (
              task.github_issue_url ? (
                <a
                  href={task.github_issue_url}
                  target="_blank"
                  rel="noreferrer"
                  className="font-mono-code rounded border border-[#d4d1c7] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
                >
                  GH #{task.github_issue_number}
                </a>
              ) : (
                <span className="font-mono-code rounded border border-[#d4d1c7] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#111110]">
                  GH #{task.github_issue_number}
                </span>
              )
            ) : null}
          </div>
          <div className="flex items-center gap-2">
            {!readOnly && task && !editing && (
              <button
                type="button"
                onClick={() => setEditing(true)}
                className="inline-flex min-h-[38px] items-center rounded-md border border-[#d4d1c7] bg-white px-3 py-1 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0 sm:px-2.5"
              >
                Edit
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-md p-1.5 text-[#8a877f] hover:bg-[#f3f2ec] hover:text-[#111110] sm:min-h-0 sm:min-w-0 sm:p-1"
              aria-label="Close task drawer"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto px-5 py-4 space-y-5">
          {error && (
            <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3 py-2 text-xs text-[#b91c1c]">
              {error}
            </div>
          )}
          {notice && (
            <div className="rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-3 py-2 text-xs text-[#0e6b44]">
              {notice}
            </div>
          )}

          {!task ? (
            <p className="text-xs text-[#8a877f]">Loading task details...</p>
          ) : editing ? (
            <form onSubmit={handleSave} className="space-y-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Title</label>
                <input
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Specification</label>
                <textarea
                  rows={4}
                  value={spec}
                  onChange={(e) => setSpec(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Priority</label>
                  <select
                    value={priority}
                    onChange={(e) => setPriority(Number(e.target.value))}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value={0}>P0 — Critical</option>
                    <option value={1}>P1 — High</option>
                    <option value={2}>P2 — Normal</option>
                    <option value={3}>P3 — Low</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Labels</label>
                  <input
                    value={labelsInput}
                    onChange={(e) => setLabelsInput(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Scope Locks (comma globs)</label>
                <input
                  value={scopesInput}
                  onChange={(e) => setScopesInput(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Depends On (comma task IDs)</label>
                <input
                  value={depsInput}
                  onChange={(e) => setDepsInput(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div className="flex justify-end gap-2 pt-1">
                <button
                  type="button"
                  onClick={() => setEditing(false)}
                  className="rounded-lg border border-[#d4d1c7] px-3 py-1.5 text-xs text-[#57554e]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busy}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6]"
                >
                  <Save className="h-3.5 w-3.5" /> Save Changes
                </button>
              </div>
            </form>
          ) : (
            <>
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[11px] font-medium text-[#57554e]">
                    P{task.priority}
                  </span>
                  <span className="rounded border border-[#e5e3dc] bg-[#f3f2ec] px-2 py-0.5 text-[11px] font-medium text-[#111110]">
                    {task.status.replace('_', ' ')}
                  </span>
                  {task.lease_mode !== 'none' && (
                    <span className="font-mono-code rounded border border-[#fde68a] bg-[#fffbeb] px-2 py-0.5 text-[10px] font-medium text-[#9a4d09]">
                      lease: {task.lease_mode}
                    </span>
                  )}
                </div>
                <h2 className="mt-2.5 text-lg font-semibold tracking-[-0.02em] text-[#111110]">
                  {task.title}
                </h2>
                <p className="mt-2 whitespace-pre-wrap text-sm leading-relaxed text-[#57554e]">
                  {task.spec_markdown}
                </p>
              </div>

              {/* Metadata Grid */}
              <div className="grid grid-cols-1 gap-3 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] p-3.5 text-xs sm:grid-cols-2">
                <div>
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Claimed Owner
                  </div>
                  <div className="mt-1 font-medium text-[#111110]">
                    {task.claimed_by_login || 'Unclaimed (ready when unblocked)'}
                  </div>
                  {task.claimed_by_run_id && (
                    <button
                      type="button"
                      onClick={() => {
                        onClose();
                        onSelectRun(task.claimed_by_run_id!);
                      }}
                      className="font-mono-code mt-1 inline-flex items-center gap-1 text-[11px] text-[#1d4ed8] hover:underline"
                    >
                      <GitBranch className="h-3 w-3" />
                      {task.branch || task.claimed_by_run_id}
                    </button>
                  )}
                </div>
                <div>
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Labels
                  </div>
                  <div className="mt-1 flex flex-wrap gap-1">
                    {task.labels.map((l) => (
                      <span
                        key={l}
                        className="rounded border border-[#e5e3dc] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#57554e]"
                      >
                        {l}
                      </span>
                    ))}
                  </div>
                </div>
                <div className="sm:col-span-2">
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Declared Scope Locks
                  </div>
                  <div className="mt-1 flex flex-wrap gap-1.5">
                    {task.scope_paths.length > 0 ? (
                      task.scope_paths.map((sp) => (
                        <span
                          key={sp}
                          className="font-mono-code inline-flex items-center gap-1 break-all rounded border border-[#e5e3dc] bg-white px-2 py-0.5 text-[11px] text-[#111110]"
                        >
                          <Lock className="h-3 w-3 shrink-0 text-[#b45309]" />
                          {sp}
                        </span>
                      ))
                    ) : (
                      <span className="text-[#8a877f]">No file-path lock restrictions</span>
                    )}
                  </div>
                </div>
                {task.depends_on.length > 0 && (
                  <div className="sm:col-span-2">
                    <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                      Blocked By (DAG)
                    </div>
                    <div className="mt-1 flex flex-wrap gap-1.5">
                      {task.depends_on.map((dep) => (
                        <button
                          key={dep}
                          type="button"
                          onClick={() => onSelectTask(dep)}
                          className="font-mono-code rounded border border-[#d4d1c7] bg-white px-2 py-0.5 text-[11px] text-[#111110] hover:bg-[#f3f2ec]"
                        >
                          {dep}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>

              {/* Subtasks */}
              <div>
                <div className="mb-2 flex items-center justify-between">
                  <h3 className="text-xs font-semibold uppercase tracking-wider text-[#8a877f]">
                    Subtasks ({subtasks.length})
                  </h3>
                  {!readOnly && (
                    <button
                      type="button"
                      onClick={() => onAddSubtask(task.id, task.repo)}
                      className="inline-flex items-center gap-1 text-xs font-medium text-[#111110] hover:underline"
                    >
                      <Plus className="h-3.5 w-3.5" /> Add subtask
                    </button>
                  )}
                </div>
                {subtasks.length > 0 ? (
                  <div className="divide-y divide-[#e5e3dc] rounded-lg border border-[#e5e3dc] bg-white">
                    {subtasks.map((st) => (
                      <button
                        key={st.id}
                        type="button"
                        onClick={() => onSelectTask(st.id)}
                        className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs hover:bg-[#faf9f6]"
                      >
                        <span className="truncate font-medium text-[#111110]">
                          <span className="font-mono-code mr-1.5 text-[#8a877f]">{st.id}</span>
                          {st.title}
                        </span>
                        <span className="shrink-0 rounded bg-[#f3f2ec] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                          {st.status}
                        </span>
                      </button>
                    ))}
                  </div>
                ) : (
                  <p className="text-xs text-[#8a877f]">No child subtasks yet.</p>
                )}
              </div>

              {/* Activity & Comments */}
              <div>
                <h3 className="mb-2 flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wider text-[#8a877f]">
                  <MessageSquare className="h-3.5 w-3.5" /> Activity & Comments ({activity.length})
                </h3>
                <div className="space-y-2">
                  {activity.map((ev) => (
                    <div
                      key={ev.id}
                      className={`rounded-lg border px-3 py-2 text-xs ${
                        ev.kind === 'comment'
                          ? 'border-[#d4d1c7] bg-white'
                          : 'border-[#e5e3dc] bg-[#faf9f6]'
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2 text-[11px] text-[#8a877f]">
                        <span className="font-medium text-[#111110]">{ev.actor_login}</span>
                        <span className="font-mono-code uppercase">{ev.kind}</span>
                      </div>
                      <p className="mt-1 text-[#57554e]">{ev.body}</p>
                    </div>
                  ))}
                </div>

                {!readOnly && (
                  <form onSubmit={handleComment} className="mt-3 flex gap-2">
                    <input
                      value={comment}
                      onChange={(e) => setComment(e.target.value)}
                      placeholder="Leave guidance or handoff note for agents..."
                      className="flex-1 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:bg-white focus:outline-none"
                    />
                    <button
                      type="submit"
                      disabled={busy || !comment.trim()}
                      className="rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50"
                    >
                      Comment
                    </button>
                  </form>
                )}
              </div>
            </>
          )}
        </div>

        {/* Sticky Footer Controls */}
        {!readOnly && task && !editing && (
          <div className="flex items-center justify-between gap-2 border-t border-[#e5e3dc] bg-[#faf9f6] px-4 py-3 sm:px-5">
            {task.status === 'planned' ? (
              <div className="flex flex-1 items-center gap-2">
                <select
                  value={runner}
                  onChange={(e) => setRunner(e.target.value as 'claude-max' | 'gemini-ultra')}
                  className="min-h-[38px] rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs text-[#111110] sm:min-h-0"
                >
                  <option value="claude-max">Claude Max</option>
                  <option value="gemini-ultra">Gemini Ultra</option>
                </select>
                <button
                  type="button"
                  disabled={busy}
                  onClick={handleSpawn}
                  className="inline-flex min-h-[38px] flex-1 items-center justify-center gap-1.5 whitespace-nowrap rounded-lg bg-[#111110] px-3.5 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
                >
                  <Play className="h-3.5 w-3.5" /> Spawn Agent
                </button>
              </div>
            ) : (
              <div className="flex flex-1 flex-wrap items-center gap-1.5 sm:gap-2">
                {task.status !== 'in_review' && task.status !== 'done' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleTransition('in_review')}
                    className="min-h-[38px] whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0 sm:px-3"
                  >
                    In Review
                  </button>
                )}
                {task.status !== 'done' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => handleTransition('done')}
                    className="inline-flex min-h-[38px] items-center gap-1 whitespace-nowrap rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-xs font-medium text-white hover:bg-[#0a5737] sm:min-h-0 sm:px-3"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" /> Done
                  </button>
                )}
                {task.claimed_by_run_id && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={handleRelease}
                    className="inline-flex min-h-[38px] items-center gap-1 whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#57554e] hover:bg-[#f3f2ec] sm:min-h-0 sm:px-3"
                  >
                    <Unlock className="h-3.5 w-3.5" /> Release
                  </button>
                )}
              </div>
            )}

            <button
              type="button"
              disabled={busy}
              onClick={handleDelete}
              className="inline-flex min-h-[38px] min-w-[38px] shrink-0 items-center justify-center rounded-lg border border-transparent p-1.5 text-[#8a877f] hover:border-[#fecaca] hover:bg-[#fef2f2] hover:text-[#b91c1c] sm:min-h-0 sm:min-w-0"
              title="Delete task"
              aria-label="Delete task"
            >
              <Trash2 className="h-4 w-4" />
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
