import {
  CheckCircle2,
  FolderGit2,
  GitBranch,
  Play,
  Plus,
  ShieldCheck,
  Trash2,
  Wrench,
  X,
} from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { api } from '../api';
import type { RegisteredRepo } from '../types';

interface Props {
  repos: RegisteredRepo[];
  readOnly: boolean;
  onRefresh: () => void;
  onLaunchWorktree: (repo: RegisteredRepo) => void;
}

export function ReposView({ repos, readOnly, onRefresh, onLaunchWorktree }: Props) {
  const [addOpen, setAddOpen] = useState(false);
  const [name, setName] = useState('');
  const [localPath, setLocalPath] = useState('');
  const [branch, setBranch] = useState('main');
  const [runner, setRunner] = useState<'claude-max' | 'gemini-ultra'>('claude-max');
  const [busyId, setBusyId] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');

  const handleRegister = async (e: FormEvent) => {
    e.preventDefault();
    setBusyId('add');
    setError('');
    setNotice('');
    try {
      const created = await api.registerRepo({
        name: name.trim(),
        local_path: localPath.trim(),
        default_branch: branch.trim() || 'main',
        default_runner: runner,
      });
      setNotice(`Registered ${created.name} (${created.local_path}).`);
      setAddOpen(false);
      setName('');
      setLocalPath('');
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to register repository');
    } finally {
      setBusyId(null);
    }
  };

  const handleInit = async (repo: RegisteredRepo) => {
    setBusyId(repo.id);
    setError('');
    setNotice('');
    try {
      const res = await api.initRepo(repo.id, false);
      const created = res.scaffold.created?.length ?? 0;
      const skipped = res.scaffold.skipped?.length ?? 0;
      setNotice(
        created > 0
          ? `Scaffolded ${res.scaffold.created.join(', ')} in ${repo.name}.`
          : `${repo.name} already initialized (${skipped} files preserved).`,
      );
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Scaffold failed');
    } finally {
      setBusyId(null);
    }
  };

  const handleRemove = async (repo: RegisteredRepo) => {
    setBusyId(repo.id);
    setError('');
    setNotice('');
    try {
      await api.deleteRepo(repo.id);
      setNotice(`Unregistered ${repo.name}.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Remove failed');
    } finally {
      setBusyId(null);
    }
  };

  const configuredCount = repos.filter((r) => r.has_pipeline).length;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3 border-b border-[#e5e3dc] pb-4">
        <div>
          <h1 className="text-xl font-semibold tracking-[-0.03em] text-[#111110]">Repositories</h1>
          <p className="mt-0.5 text-xs text-[#57554e]">
            Registered Git repositories provisioned into isolated worktrees with native PreToolUse guard hooks ({repos.length} registered · {configuredCount} with pipeline.yaml).
          </p>
        </div>
        {!readOnly && (
          <button
            type="button"
            onClick={() => {
              setError('');
              setAddOpen(true);
            }}
            className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
          >
            <Plus className="h-3.5 w-3.5" />
            Register Repo
          </button>
        )}
      </div>

      {notice && (
        <div className="rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-3.5 py-2 text-xs text-[#0e6b44]">
          {notice}
        </div>
      )}
      {error && (
        <div
          role="alert"
          className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2 text-xs font-medium text-[#b91c1c]"
        >
          {error}
        </div>
      )}

      <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
        {repos.map((r) => (
          <div
            key={r.id}
            className="flex flex-col justify-between gap-3 px-4 py-4 transition hover:bg-[#faf9f6] lg:flex-row lg:items-center"
          >
            <div className="min-w-0 flex-1 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <FolderGit2 className="h-4 w-4 shrink-0 text-[#111110]" />
                <span className="font-mono-code text-sm font-semibold text-[#111110]">{r.name}</span>
                {r.has_pipeline ? (
                  <span className="inline-flex items-center gap-1 rounded border border-[#bbf7d0] bg-[#ecfdf5] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                    <CheckCircle2 className="h-2.5 w-2.5" /> pipeline.yaml
                  </span>
                ) : (
                  <span className="rounded border border-[#fde68a] bg-[#fffbeb] px-1.5 py-0.5 text-[10px] font-medium text-[#9a4d09]">
                    default pipeline
                  </span>
                )}
                {r.active_runs > 0 && (
                  <span className="tabular-nums rounded border border-[#d4d1c7] bg-[#f3f2ec] px-1.5 py-0.5 text-[10px] font-medium text-[#111110]">
                    {r.active_runs} active worktree{r.active_runs > 1 ? 's' : ''}
                  </span>
                )}
              </div>

              <div className="font-mono-code break-all text-[11px] text-[#57554e]">{r.local_path}</div>

              <div className="font-mono-code flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-[#8a877f]">
                <span className="inline-flex items-center gap-1">
                  <GitBranch className="h-3 w-3" />
                  {r.current_branch || r.default_branch}
                  {r.head_sha ? ` @ ${r.head_sha}` : ''}
                </span>
                <span>default: {r.default_runner}</span>
                <span className="inline-flex items-center gap-1">
                  <ShieldCheck className="h-3 w-3 text-[#0e6b44]" />
                  {r.guardrail_count} repo guardrail{r.guardrail_count === 1 ? '' : 's'}
                </span>
                {r.linked_repos?.length > 0 && (
                  <span>linked: {r.linked_repos.join(', ')}</span>
                )}
              </div>
            </div>

            {!readOnly && (
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  disabled={!r.git_valid}
                  onClick={() => onLaunchWorktree(r)}
                  className="inline-flex min-h-[38px] items-center gap-1.5 whitespace-nowrap rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                >
                  <Play className="h-3 w-3" />
                  Launch Worktree
                </button>
                <button
                  type="button"
                  disabled={busyId === r.id}
                  onClick={() => void handleInit(r)}
                  className="inline-flex min-h-[38px] items-center gap-1 whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
                >
                  <Wrench className="h-3 w-3" />
                  {r.has_pipeline ? 'Verify Init' : 'Scaffold df init'}
                </button>
                <button
                  type="button"
                  disabled={busyId === r.id}
                  onClick={() => void handleRemove(r)}
                  title="Unregister repository"
                  aria-label="Unregister repository"
                  className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-lg border border-transparent p-1.5 text-[#8a877f] hover:border-[#fecaca] hover:bg-[#fef2f2] hover:text-[#b91c1c] sm:min-h-0 sm:min-w-0"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            )}
          </div>
        ))}

        {repos.length === 0 && (
          <div className="bg-paper-dots px-6 py-12 text-center text-xs text-[#8a877f]">
            No Git repositories registered yet. Click “Register Repo” or run <code className="font-mono-code">df repo add</code> to enable real isolated Git worktrees.
          </div>
        )}
      </div>

      {/* Register Repo Modal */}
      {addOpen && (
        <div
          className="fixed inset-0 z-50 flex items-end justify-center bg-[#111110]/25 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
          onClick={() => setAddOpen(false)}
        >
          <div
            className="max-h-[90vh] w-full max-w-md overflow-y-auto rounded-t-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_24px_60px_rgba(17,17,16,0.16)] sm:rounded-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between border-b border-[#e5e3dc] pb-3">
              <div>
                <h2 className="text-[15px] font-semibold text-[#111110]">Register Git Repository</h2>
                <p className="mt-0.5 text-xs text-[#8a877f]">
                  Links a local checkout so darkfactory provisions real isolated worktrees &amp; hooks.
                </p>
              </div>
              <button
                type="button"
                onClick={() => setAddOpen(false)}
                className="rounded-md p-1.5 text-[#8a877f] hover:text-[#111110]"
                aria-label="Close register repo modal"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <form onSubmit={handleRegister} className="space-y-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="reg-repo-name">
                  Canonical Name (org/repo)
                </label>
                <input
                  id="reg-repo-name"
                  required
                  placeholder="e.g. exotherm/billing-api"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="reg-repo-path">
                  Local Checkout Path
                </label>
                <input
                  id="reg-repo-path"
                  required
                  placeholder="/path/to/git/repo"
                  value={localPath}
                  onChange={(e) => setLocalPath(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="reg-repo-branch">
                    Default Branch
                  </label>
                  <input
                    id="reg-repo-branch"
                    value={branch}
                    onChange={(e) => setBranch(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]" htmlFor="reg-repo-runner">
                    Default Runner
                  </label>
                  <select
                    id="reg-repo-runner"
                    value={runner}
                    onChange={(e) => setRunner(e.target.value as 'claude-max' | 'gemini-ultra')}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="claude-max">Claude Pro Max</option>
                    <option value="gemini-ultra">Gemini Ultra</option>
                  </select>
                </div>
              </div>
              <div className="flex justify-end gap-2 border-t border-[#e5e3dc] pt-3">
                <button
                  type="button"
                  onClick={() => setAddOpen(false)}
                  className="rounded-lg border border-[#d4d1c7] bg-white px-3.5 py-2 text-xs text-[#57554e]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busyId === 'add'}
                  className="rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50"
                >
                  Register
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
