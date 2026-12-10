import { X } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api } from '../api';
import { ALL_HARNESS_OPTIONS } from './ui';
import type { RegisteredRepo } from '../types';

interface NewTaskModalProps {
  mode: 'task' | 'run';
  parentId?: string;
  defaultRepo?: string;
  defaultBranch?: string;
  defaultRunner?: string;
  repos?: RegisteredRepo[];
  onClose: () => void;
  onCreated: () => void;
}

export function NewTaskModal({
  mode,
  parentId,
  defaultRepo = 'org/billing-api',
  defaultBranch = 'main',
  defaultRunner = 'claude-max',
  repos = [],
  onClose,
  onCreated,
}: NewTaskModalProps) {
  const [repo, setRepo] = useState(defaultRepo);
  const [title, setTitle] = useState('');
  const [spec, setSpec] = useState('');
  const [scopes, setScopes] = useState('internal/payments/**');
  const [deps, setDeps] = useState(parentId ?? '');
  const [labels, setLabels] = useState(parentId ? 'subtask' : 'backend');
  const [runner, setRunner] = useState<string>(defaultRunner || 'claude-max');
  const [baseBranch, setBaseBranch] = useState(defaultBranch);
  const [backend, setBackend] = useState('');
  const [isolateNetwork, setIsolateNetwork] = useState(false);
  const [priority, setPriority] = useState(1);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError('');
    try {
      if (mode === 'task') {
        await api.createTask({
          parent_id: parentId,
          repo: repo.trim(),
          title: title.trim(),
          spec_markdown: spec.trim() || title.trim(),
          priority,
          labels: labels
            .split(',')
            .map((s) => s.trim())
            .filter(Boolean),
          scope_paths: scopes
            .split(',')
            .map((s) => s.trim())
            .filter(Boolean),
          depends_on: deps
            .split(',')
            .map((s) => s.trim())
            .filter(Boolean),
          preferred_harness: runner,
        });
      } else {
        await api.spawnRun({
          repo: repo.trim(),
          base_branch: baseBranch.trim() || 'main',
          backend: backend || undefined,
          isolate_network: isolateNetwork,
          title: title.trim(),
          prompt: spec.trim() || title.trim(),
          runner,
          simulate_only: true,
        });
      }
      onCreated();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Request failed');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-end justify-center bg-[#111110]/25 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
      onClick={onClose}
    >
      <div
        className="max-h-[90vh] w-full max-w-lg overflow-y-auto rounded-t-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_24px_60px_rgba(17,17,16,0.16)] sm:rounded-xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-4 flex items-center justify-between border-b border-[#e5e3dc] pb-3">
          <div>
            <h2 className="text-[15px] font-semibold tracking-[-0.02em] text-[#111110]">
              {mode === 'task'
                ? parentId
                  ? `Add Subtask to ${parentId}`
                  : 'New Shared Task'
                : 'Launch Isolated Agent Run'}
            </h2>
            <p className="mt-0.5 text-xs text-[#8a877f]">
              {mode === 'task'
                ? 'Queued with atomic host-wide claiming and optional scope locks.'
                : 'Provisions a dedicated Git worktree, port block, and sandbox.'}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-md p-1.5 text-[#8a877f] hover:bg-[#f3f2ec] hover:text-[#111110]"
            aria-label="Close modal"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5">
          <div>
            <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-repo">
              Repository
            </label>
            <input
              id="df-repo"
              required
              value={repo}
              onChange={(e) => setRepo(e.target.value)}
              className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
            />
            {repos.length > 0 && (
              <div className="mt-1.5 flex flex-wrap gap-1.5">
                {repos.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => {
                      setRepo(r.name);
                      setBaseBranch(r.default_branch || 'main');
                      if (r.default_runner) {
                        setRunner(r.default_runner);
                      }
                    }}
                    className={`font-mono-code rounded border px-2 py-0.5 text-[10px] transition ${
                      repo === r.name
                        ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                        : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#111110]'
                    }`}
                  >
                    {r.name}
                  </button>
                ))}
              </div>
            )}
          </div>

          <div>
            <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-title">
              Title
            </label>
            <input
              id="df-title"
              required
              placeholder="e.g. Add webhook signature verification"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:bg-white focus:outline-none"
            />
          </div>

          <div>
            <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-spec">
              Specification / Prompt
            </label>
            <textarea
              id="df-spec"
              rows={3}
              placeholder="Acceptance criteria, test commands, and module constraints..."
              value={spec}
              onChange={(e) => setSpec(e.target.value)}
              className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:bg-white focus:outline-none"
            />
          </div>

          {mode === 'task' ? (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-scopes">
                    Scope Locks (comma globs)
                  </label>
                  <input
                    id="df-scopes"
                    value={scopes}
                    onChange={(e) => setScopes(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-deps">
                    Depends On (task IDs)
                  </label>
                  <input
                    id="df-deps"
                    placeholder="DF-101"
                    value={deps}
                    onChange={(e) => setDeps(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-labels">
                    Labels
                  </label>
                  <input
                    id="df-labels"
                    value={labels}
                    onChange={(e) => setLabels(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-prio">
                    Priority
                  </label>
                  <select
                    id="df-prio"
                    value={priority}
                    onChange={(e) => setPriority(Number(e.target.value))}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  >
                    <option value={0}>P0 — Critical</option>
                    <option value={1}>P1 — High</option>
                    <option value={2}>P2 — Normal</option>
                    <option value={3}>P3 — Low</option>
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Preferred Agent Harness</label>
                <select
                  value={runner}
                  onChange={(e) => setRunner(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                >
                  {ALL_HARNESS_OPTIONS.map((h) => (
                    <option key={h.id} value={h.id}>
                      {h.label}
                    </option>
                  ))}
                </select>
              </div>
            </>
          ) : (
            <div className="space-y-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Initial Agent Harness</label>
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                  {ALL_HARNESS_OPTIONS.map((h) => (
                    <button
                      key={h.id}
                      type="button"
                      onClick={() => setRunner(h.id)}
                      className={`rounded-lg border px-2.5 py-2 text-xs font-medium transition ${
                        runner === h.id
                          ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                          : 'border-[#d4d1c7] bg-[#faf9f6] text-[#57554e] hover:border-[#111110]'
                      }`}
                    >
                      {h.short}
                    </button>
                  ))}
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-base-branch">
                    Base Branch
                  </label>
                  <input
                    id="df-base-branch"
                    value={baseBranch}
                    onChange={(e) => setBaseBranch(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="df-backend">
                    Multiplexer
                  </label>
                  <select
                    id="df-backend"
                    value={backend}
                    onChange={(e) => setBackend(e.target.value)}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                  >
                    <option value="">Auto (herdr → tmux)</option>
                    <option value="herdr">herdr-core (OpenRPC)</option>
                    <option value="tmux">tmux</option>
                  </select>
                </div>
              </div>
              <label className="flex cursor-pointer items-center justify-between gap-3 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2.5 text-xs">
                <div>
                  <div className="font-medium text-[#111110]">Strict Network Isolation (--unshare-net)</div>
                  <div className="text-[11px] text-[#8a877f]">
                    Block outbound internet inside Bubblewrap sandbox for offline verification runs.
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={isolateNetwork}
                  onChange={(e) => setIsolateNetwork(e.target.checked)}
                  className="h-4 w-4 accent-[#111110]"
                />
              </label>
            </div>
          )}

          {error && (
            <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3 py-2 text-xs text-[#b91c1c]">
              {error}
            </div>
          )}

          <div className="flex justify-end gap-2 border-t border-[#e5e3dc] pt-3">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-[#d4d1c7] bg-white px-4 py-2 text-xs font-medium text-[#57554e] hover:bg-[#f3f2ec]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50"
            >
              {submitting ? 'Working...' : mode === 'task' ? 'Create Task' : 'Launch Agent'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
