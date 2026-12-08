import { X } from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { api } from '../api';

interface NewTaskModalProps {
  mode: 'task' | 'run';
  onClose: () => void;
  onCreated: () => void;
}

export function NewTaskModal({ mode, onClose, onCreated }: NewTaskModalProps) {
  const [repo, setRepo] = useState('org/billing-api');
  const [title, setTitle] = useState('');
  const [spec, setSpec] = useState('');
  const [scopes, setScopes] = useState('internal/payments/**');
  const [deps, setDeps] = useState('');
  const [labels, setLabels] = useState('backend');
  const [runner, setRunner] = useState<'claude-max' | 'gemini-ultra'>('claude-max');
  const [priority, setPriority] = useState(1);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    setError('');
    try {
      if (mode === 'task') {
        await api.createTask({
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
        });
      } else {
        await api.spawnRun({
          repo: repo.trim(),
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
    <div className="fixed inset-0 z-50 flex items-end justify-center bg-black/70 p-0 backdrop-blur-xs sm:items-center sm:p-4">
      <div className="w-full max-w-lg rounded-t-2xl border border-[#242b3a] bg-[#12161f] p-5 shadow-2xl sm:rounded-2xl">
        <div className="mb-4 flex items-center justify-between">
          <h2 className="text-base font-semibold">
            {mode === 'task' ? 'Plan Shared AI Task' : 'Launch Isolated Agent Run'}
          </h2>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-[#1d2331] hover:text-white"
            aria-label="Close modal"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="space-y-3.5">
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-repo">
              Repository
            </label>
            <input
              id="df-repo"
              required
              value={repo}
              onChange={(e) => setRepo(e.target.value)}
              className="w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-title">
              Title
            </label>
            <input
              id="df-title"
              required
              placeholder="e.g. Add webhook signature verification"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              className="w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-spec">
              Specification / Prompt
            </label>
            <textarea
              id="df-spec"
              rows={3}
              placeholder="Acceptance criteria, test commands, and boundaries..."
              value={spec}
              onChange={(e) => setSpec(e.target.value)}
              className="w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          {mode === 'task' ? (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-scopes">
                    Scope Locks (comma-separated globs)
                  </label>
                  <input
                    id="df-scopes"
                    value={scopes}
                    onChange={(e) => setScopes(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-deps">
                    Depends On (task IDs)
                  </label>
                  <input
                    id="df-deps"
                    placeholder="DF-101"
                    value={deps}
                    onChange={(e) => setDeps(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-xs text-white focus:border-indigo-500 focus:outline-none"
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-labels">
                    Labels
                  </label>
                  <input
                    id="df-labels"
                    value={labels}
                    onChange={(e) => setLabels(e.target.value)}
                    className="w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-400" htmlFor="df-prio">
                    Priority
                  </label>
                  <select
                    id="df-prio"
                    value={priority}
                    onChange={(e) => setPriority(Number(e.target.value))}
                    className="w-full rounded-lg border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-sm text-white"
                  >
                    <option value={0}>P0 — Critical</option>
                    <option value={1}>P1 — High</option>
                    <option value={2}>P2 — Normal</option>
                    <option value={3}>P3 — Low</option>
                  </select>
                </div>
              </div>
            </>
          ) : (
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-400">Initial Model Runner</label>
              <div className="grid grid-cols-2 gap-2">
                {(['claude-max', 'gemini-ultra'] as const).map((r) => (
                  <button
                    key={r}
                    type="button"
                    onClick={() => setRunner(r)}
                    className={`rounded-lg border px-3 py-2 text-xs font-medium transition ${
                      runner === r
                        ? 'border-indigo-400 bg-indigo-500/20 text-indigo-200'
                        : 'border-[#2c3547] bg-[#0b0d11] text-slate-300'
                    }`}
                  >
                    {r === 'claude-max' ? 'Claude Pro Max (claude)' : 'Gemini Ultra (agy)'}
                  </button>
                ))}
              </div>
            </div>
          )}

          {error && (
            <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-300">
              {error}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-[#2c3547] px-4 py-2 text-xs font-medium text-slate-300 hover:bg-[#1a202d]"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="rounded-lg bg-indigo-500 px-4 py-2 text-xs font-semibold text-white hover:bg-indigo-400 disabled:opacity-50"
            >
              {submitting ? 'Working...' : mode === 'task' ? 'Create Planned Task' : 'Launch Agent'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
