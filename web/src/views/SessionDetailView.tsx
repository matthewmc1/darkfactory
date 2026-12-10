import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  ExternalLink,
  GitBranch,
  GitCommitHorizontal,
  Lock,
  Pause,
  Play,
  RefreshCw,
  Send,
  Share2,
  ShieldCheck,
  Square,
  Terminal as TerminalIcon,
  Trash2,
} from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api } from '../api';
import { OpenInHarnessPopover } from '../components/OpenInHarnessPopover';
import { TerminalDrawer } from '../components/TerminalDrawer';
import { ALL_HARNESS_OPTIONS } from '../components/ui';
import type { HarnessCatalog, PolicyCheckResp, SessionInspectResp, ShareLinkRecord } from '../types';

interface SessionDetailViewProps {
  runId: string;
  catalog?: HarnessCatalog | null;
  readOnly: boolean;
  onBack: () => void;
  onRefresh: () => void;
}

type DetailTab = 'timeline' | 'diff' | 'isolation' | 'handoff';

export function SessionDetailView({ runId, catalog = null, readOnly, onBack, onRefresh }: SessionDetailViewProps) {
  const [data, setData] = useState<SessionInspectResp | null>(null);
  const [shares, setShares] = useState<ShareLinkRecord[]>([]);
  const [subTab, setSubTab] = useState<DetailTab>('timeline');
  const [promptInput, setPromptInput] = useState('');
  const [squashMsg, setSquashMsg] = useState('');
  const [policyCmd, setPolicyCmd] = useState('');
  const [policyResult, setPolicyResult] = useState<PolicyCheckResp | null>(null);
  const [teardownDirty, setTeardownDirty] = useState(false);
  const [terminalOpen, setTerminalOpen] = useState(false);
  const [latestShareURL, setLatestShareURL] = useState('');
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  const load = async () => {
    try {
      const resp = await api.inspectRun(runId);
      setData(resp);
      if (!readOnly) {
        api.listShares(runId).then(setShares).catch(() => {});
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load run');
    }
  };

  useEffect(() => {
    void load();
  }, [runId]);

  const handleSend = async (e: FormEvent) => {
    e.preventDefault();
    if (!promptInput.trim()) return;
    setError('');
    setBusy(true);
    try {
      await api.sendInput(runId, promptInput.trim() + '\n');
      setPromptInput('');
      setNotice('Instruction sent to session.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to send input');
    } finally {
      setBusy(false);
    }
  };

  const handleSwitch = async (targetOverride?: string) => {
    if (!data) return;
    const next = targetOverride || (data.run.active_runner === 'claude-max' ? 'gemini-ultra' : 'claude-max');
    if (next === data.run.active_runner) return;
    setError('');
    setBusy(true);
    try {
      const res = await api.switchModel(runId, next, 'Manual harness handoff from web console');
      setNotice(`Handed off to ${res.to_runner} (deterministic handoff.md written, task lease preserved).`);
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Model switch failed');
    } finally {
      setBusy(false);
    }
  };

  const handlePauseResume = async () => {
    if (!data) return;
    setError('');
    setBusy(true);
    try {
      if (data.run.state === 'paused' || data.run.state === 'blocked_approval') {
        await api.resumeRun(runId);
        setNotice('Session resumed.');
      } else {
        await api.interruptRun(runId);
        setNotice('Session paused.');
      }
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Action failed');
    } finally {
      setBusy(false);
    }
  };

  const handleSquash = async (e: FormEvent) => {
    e.preventDefault();
    if (!squashMsg.trim()) return;
    setError('');
    setBusy(true);
    try {
      const res = await api.squashWIP(runId, squashMsg.trim());
      setSquashMsg('');
      setNotice(`Squashed WIP checkpoints into commit ${res.sha}.`);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Squash failed');
    } finally {
      setBusy(false);
    }
  };

  const handleShare = async () => {
    setError('');
    try {
      const res = await api.createShare(runId);
      setLatestShareURL(res.share_url);
      if (navigator.clipboard) {
        await navigator.clipboard.writeText(res.share_url).catch(() => {});
      }
      setNotice('Created expiring read-only Tailscale share link.');
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Share link creation failed');
    }
  };

  const handleRevokeShare = async (hash: string) => {
    await api.revokeShare(runId, hash);
    setNotice('Share link revoked.');
    await load();
  };

  const handleStop = async () => {
    setError('');
    try {
      await api.stopRun(runId);
      setNotice('Run stopped and port slot released.');
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Stop failed');
    }
  };

  const handleArchive = async () => {
    setError('');
    try {
      await api.deleteRun(runId);
      onRefresh();
      onBack();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Archive failed');
    }
  };

  const handlePolicyCheck = async (enforceGate: boolean) => {
    if (!policyCmd.trim()) return;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const res = await api.checkPolicy(runId, policyCmd.trim(), enforceGate);
      setPolicyResult(res);
      if (res.approval) {
        setNotice(`Approval gate enforced — created ${res.approval.id} and paused run in blocked_approval.`);
        await load();
        onRefresh();
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Policy evaluation failed');
    } finally {
      setBusy(false);
    }
  };

  const handleDriftCheck = async () => {
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const res = await api.checkDrift(runId);
      setNotice(
        res.scope_drift_files.length > 0
          ? `Scope drift detected on ${res.scope_drift_files.length} peer-locked file(s).`
          : `Scope verification clean (${res.changed_files.length} changed file(s) checked).`,
      );
      await load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Drift check failed');
    } finally {
      setBusy(false);
    }
  };

  const handleCheckpoint = async () => {
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const res = await api.checkpointRun(runId, 'manual');
      setTeardownDirty(false);
      setNotice(
        res.created
          ? `Created reversible WIP checkpoint ${res.sha}.`
          : 'Working tree is already clean — no new WIP checkpoint needed.',
      );
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Checkpoint failed');
    } finally {
      setBusy(false);
    }
  };

  const handleTeardown = async (force: boolean) => {
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const res = await api.teardownRun(runId, force);
      setTeardownDirty(false);
      setNotice(
        `Worktree teardown complete (worktree removed: ${res.worktree_removed ? 'yes' : 'no'}, state: ${res.state}).`,
      );
      await load();
      onRefresh();
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Teardown failed';
      if (msg.includes('worktree_dirty')) {
        setTeardownDirty(true);
      }
      setError(msg);
    } finally {
      setBusy(false);
    }
  };

  if (!data) {
    return (
      <div className="space-y-3">
        <button type="button" onClick={onBack} className="inline-flex items-center gap-1.5 text-xs text-[#57554e] hover:text-[#111110]">
          <ArrowLeft className="h-3.5 w-3.5" /> Back
        </button>
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-6 text-sm text-[#57554e]">
          {error || 'Loading session...'}
        </div>
      </div>
    );
  }

  const { run } = data;
  const altRunner = run.active_runner === 'claude-max' ? 'Gemini Ultra' : 'Claude Max';
  const wipCount = (data.commits ?? []).filter((c) => c.is_wip).length;

  return (
    <div className="space-y-4">
      {/* Top Action Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center gap-1.5 text-xs font-medium text-[#57554e] hover:text-[#111110]"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> Sessions
        </button>

        <div className="flex flex-wrap items-center gap-1.5">
          <OpenInHarnessPopover
            label="Open in AGY"
            catalog={catalog}
            repo={run.repo}
            workdir={run.worktree_path}
            taskId={run.task_id}
            runId={run.id}
            title={run.title}
            promptBrief={run.prompt}
            onDispatchManaged={!readOnly ? (targetId) => void handleSwitch(targetId) : undefined}
          />
          {!readOnly && (
            <select
              aria-label="Handoff session to another harness"
              disabled={busy}
              value={run.active_runner}
              onChange={(e) => void handleSwitch(e.target.value)}
              className="min-h-[38px] rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] sm:min-h-0"
            >
              {ALL_HARNESS_OPTIONS.map((h) => (
                <option key={h.id} value={h.id}>
                  Harness: {h.short}
                </option>
              ))}
            </select>
          )}
          {run.preview_url && (
            <a
              href={run.preview_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#0e6b44] hover:bg-[#ecfdf5] sm:min-h-0"
            >
              <ExternalLink className="h-3.5 w-3.5" />
              Preview
            </a>
          )}
          {!readOnly && (
            <>
              <button
                type="button"
                disabled={busy}
                onClick={handlePauseResume}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
              >
                {run.state === 'paused' || run.state === 'blocked_approval' ? (
                  <>
                    <Play className="h-3.5 w-3.5" /> Resume
                  </>
                ) : (
                  <>
                    <Pause className="h-3.5 w-3.5" /> Pause
                  </>
                )}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleSwitch()}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                Switch to {altRunner}
              </button>
              <button
                type="button"
                onClick={() => setTerminalOpen(true)}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
              >
                <TerminalIcon className="h-3.5 w-3.5" />
                Terminal
              </button>
              <button
                type="button"
                onClick={handleShare}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#57554e] hover:bg-[#f3f2ec] sm:min-h-0"
              >
                <Share2 className="h-3.5 w-3.5" /> Share
              </button>
              <button
                type="button"
                onClick={handleStop}
                className="inline-flex min-h-[38px] items-center gap-1 rounded-lg border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#b91c1c] hover:bg-[#fef2f2] sm:min-h-0"
              >
                <Square className="h-3 w-3" /> Stop
              </button>
              <button
                type="button"
                onClick={handleArchive}
                title="Archive run"
                aria-label="Archive run"
                className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-lg border border-[#e5e3dc] bg-white p-1.5 text-[#8a877f] hover:border-[#fecaca] hover:text-[#b91c1c] sm:min-h-0 sm:min-w-0"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </>
          )}
        </div>
      </div>

      {/* Header Card */}
      <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={`rounded-md border px-2 py-0.5 text-[11px] font-medium ${
              run.active_runner === 'claude-max'
                ? 'border-[#d4d1c7] bg-[#f3f2ec] text-[#111110]'
                : 'border-[#bfdbfe] bg-[#eff6ff] text-[#1d4ed8]'
            }`}
          >
            {run.active_runner} · {run.active_model}
          </span>
          <span className="rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 text-[11px] font-medium text-[#57554e]">
            {run.state}
          </span>
          <span className="font-mono-code text-[11px] text-[#8a877f]">
            {run.backend} · port {run.port_base}
          </span>
          {run.task_id && (
            <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[11px] font-medium text-[#111110]">
              {run.task_id}
            </span>
          )}
        </div>
        <h1 className="mt-2 text-lg font-semibold tracking-[-0.02em] text-[#111110]">{run.title}</h1>
        <p className="font-mono-code mt-1 inline-flex items-center gap-1.5 text-xs text-[#57554e]">
          <GitBranch className="h-3.5 w-3.5 text-[#0e6b44]" />
          {run.repo} @ {run.branch}
        </p>
        <p className="mt-2 text-xs leading-relaxed text-[#57554e]">{run.prompt}</p>
      </div>

      {notice && (
        <div className="rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-3.5 py-2 text-xs text-[#0e6b44]">
          {notice}
        </div>
      )}
      {latestShareURL && (
        <div className="font-mono-code break-all rounded-lg border border-[#d4d1c7] bg-white px-3 py-2 text-xs text-[#111110]">
          Read-only share link: {latestShareURL}
        </div>
      )}
      {shares.length > 0 && !readOnly && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3.5 py-2 text-xs text-[#57554e]">
          <span>{shares.length} active read-only share link(s)</span>
          <button
            type="button"
            onClick={() => handleRevokeShare(shares[0]!.token_hash)}
            className="font-medium text-[#b91c1c] hover:underline"
          >
            Revoke latest
          </button>
        </div>
      )}
      {error && (
        <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2 text-xs text-[#b91c1c]">
          {error}
        </div>
      )}

      {/* Sub-navigation Tabs */}
      <div className="flex items-center gap-1 overflow-x-auto border-b border-[#e5e3dc]">
        {(
          [
            { key: 'timeline', label: `Timeline (${data.turns?.length ?? 0})` },
            { key: 'diff', label: `Diff & Commits (${data.commits?.length ?? 0})` },
            { key: 'isolation', label: 'Isolation' },
            { key: 'handoff', label: 'Model Handoff' },
          ] as const
        ).map((t) => (
          <button
            key={t.key}
            type="button"
            onClick={() => setSubTab(t.key)}
            className={`shrink-0 border-b-2 px-3.5 py-2 text-xs font-medium transition ${
              subTab === t.key
                ? 'border-[#111110] text-[#111110]'
                : 'border-transparent text-[#8a877f] hover:text-[#111110]'
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {/* Tab 1: Semantic Timeline + Live Steering */}
      {subTab === 'timeline' && (
        <div className="space-y-3">
          <div className="divide-y divide-[#e5e3dc] rounded-xl border border-[#e5e3dc] bg-white">
            {data.turns && data.turns.length > 0 ? (
              data.turns.map((turn, idx) => (
                <div key={idx} className="px-4 py-3">
                  <div className="flex items-center justify-between text-[11px] text-[#8a877f]">
                    <span className="font-semibold text-[#111110]">
                      {turn.role}
                      {turn.tool_name ? ` · ${turn.tool_name}` : ''}
                    </span>
                    <span className="font-mono-code">{turn.runner}</span>
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-[#57554e]">{turn.summary}</p>
                </div>
              ))
            ) : (
              <p className="px-4 py-8 text-center text-xs text-[#8a877f]">
                No semantic turns recorded yet. Send an instruction below or open the live terminal.
              </p>
            )}
          </div>

          {!readOnly && (
            <form onSubmit={handleSend} className="flex gap-2">
              <input
                value={promptInput}
                onChange={(e) => setPromptInput(e.target.value)}
                placeholder="Send steering instruction to active agent..."
                className="flex-1 rounded-lg border border-[#d4d1c7] bg-white px-3.5 py-2.5 text-sm text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:outline-none"
              />
              <button
                type="submit"
                disabled={busy || !promptInput.trim()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-4 py-2.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50"
              >
                <Send className="h-3.5 w-3.5" />
                Send
              </button>
            </form>
          )}
        </div>
      )}

      {/* Tab 2: Unified Diff, Commits & WIP Squash */}
      {subTab === 'diff' && (
        <div className="space-y-4">
          {!readOnly && (
            <form
              onSubmit={handleSquash}
              className="flex flex-col gap-2 rounded-xl border border-[#e5e3dc] bg-white p-3.5 sm:flex-row sm:items-center"
            >
              <div className="text-xs font-medium text-[#111110]">
                Branch commits {wipCount > 0 ? `(${wipCount} WIP)` : ''}
              </div>
              <input
                value={squashMsg}
                onChange={(e) => setSquashMsg(e.target.value)}
                placeholder="feat: clean PR commit message"
                className="flex-1 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-1.5 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
              />
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleCheckpoint()}
                  className="min-h-[38px] whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
                >
                  Checkpoint WIP
                </button>
                <button
                  type="submit"
                  disabled={busy || !squashMsg.trim()}
                  className="min-h-[38px] whitespace-nowrap rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] disabled:opacity-50 sm:min-h-0"
                >
                  Squash WIP
                </button>
              </div>
            </form>
          )}

          {data.commits && data.commits.length > 0 && (
            <div className="divide-y divide-[#e5e3dc] rounded-xl border border-[#e5e3dc] bg-white">
              {data.commits.map((c) => (
                <div key={c.sha} className="flex items-center justify-between gap-2 px-4 py-2.5 text-xs">
                  <div className="flex min-w-0 items-center gap-2">
                    <GitCommitHorizontal className="h-3.5 w-3.5 shrink-0 text-[#8a877f]" />
                    <span className="font-mono-code shrink-0 text-[#8a877f]">{c.sha}</span>
                    <span className="truncate font-medium text-[#111110]">{c.subject}</span>
                    {c.is_wip && (
                      <span className="rounded border border-[#fde68a] bg-[#fffbeb] px-1.5 py-0.5 text-[10px] font-medium text-[#9a4d09]">
                        WIP checkpoint
                      </span>
                    )}
                  </div>
                  <span className="shrink-0 text-[11px] text-[#8a877f]">{c.author}</span>
                </div>
              ))}
            </div>
          )}

          <div className="overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
            <div className="border-b border-[#e5e3dc] bg-[#f3f2ec] px-4 py-2 text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">
              Unified Diff ({data.changed_files?.length ?? 0} changed files)
            </div>
            {data.unified_diff ? (
              <pre className="font-mono-code max-h-[460px] overflow-auto p-3 text-[11px] leading-relaxed">
                {data.unified_diff.split('\n').map((line, i) => (
                  <div
                    key={i}
                    className={
                      line.startsWith('+') && !line.startsWith('+++')
                        ? 'bg-[#ecfdf5] text-[#0e6b44]'
                        : line.startsWith('-') && !line.startsWith('---')
                          ? 'bg-[#fef2f2] text-[#b91c1c]'
                          : line.startsWith('@@')
                            ? 'bg-[#eff6ff] text-[#1d4ed8]'
                            : 'text-[#57554e]'
                    }
                  >
                    {line || ' '}
                  </div>
                ))}
              </pre>
            ) : (
              <p className="px-4 py-8 text-center text-xs text-[#8a877f]">
                {data.diff_stat || 'Working tree clean — no diff against base branch.'}
              </p>
            )}
          </div>
        </div>
      )}

      {/* Tab 3: Workload Isolation & Guardrails */}
      {subTab === 'isolation' && (
        <div className="space-y-4">
          {data.isolation ? (
            <>
              <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Sandbox Engine
                  </div>
                  <div className="font-mono-code mt-1 text-sm font-semibold text-[#111110]">
                    {data.isolation.sandbox_engine}
                  </div>
                  <div className="text-[11px] text-[#8a877f]">
                    {data.isolation.runtime_os} · UID {data.isolation.owner_uid}
                  </div>
                </div>
                <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Network Policy
                  </div>
                  <div className="font-mono-code mt-1 text-sm font-semibold text-[#111110]">
                    {data.isolation.network_mode}
                  </div>
                  <div className="text-[11px] text-[#8a877f]">
                    {data.isolation.pid_isolated ? 'PID + /tmp isolated' : 'Workspace scoped'}
                  </div>
                </div>
                <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Port Allocation
                  </div>
                  <div className="font-mono-code tabular-nums mt-1 text-sm font-semibold text-[#111110]">
                    {data.isolation.port_base}–{data.isolation.port_end}
                  </div>
                  <div className="font-mono-code truncate text-[11px] text-[#8a877f]">
                    {data.isolation.compose_project}
                  </div>
                </div>
                <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-2.5">
                  <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Scope Drift
                  </div>
                  <div
                    className={`mt-1 flex items-center gap-1.5 text-sm font-semibold ${
                      (data.isolation.scope_drift_files?.length ?? 0) > 0
                        ? 'text-[#b91c1c]'
                        : 'text-[#0e6b44]'
                    }`}
                  >
                    {(data.isolation.scope_drift_files?.length ?? 0) > 0 ? (
                      <>
                        <AlertTriangle className="h-3.5 w-3.5" />
                        {data.isolation.scope_drift_files.length} conflict(s)
                      </>
                    ) : (
                      <>
                        <CheckCircle2 className="h-3.5 w-3.5" /> Clean
                      </>
                    )}
                  </div>
                  {!readOnly && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleDriftCheck()}
                      className="mt-0.5 text-[11px] font-medium text-[#111110] underline decoration-[#d4d1c7] underline-offset-2 hover:decoration-[#111110]"
                    >
                      Run drift check
                    </button>
                  )}
                </div>
              </div>

              {/* Filesystem, Secrets & Env Scrubbing */}
              <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
                <div className="space-y-3 rounded-xl border border-[#e5e3dc] bg-white p-4 text-xs">
                  <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    <ShieldCheck className="h-3.5 w-3.5 text-[#0e6b44]" />
                    Worktree &amp; Container Boundary
                  </div>
                  <div>
                    <div className="text-[11px] text-[#8a877f]">Read-Write Primary Worktree</div>
                    <div className="font-mono-code mt-0.5 break-all text-[#111110]">
                      {data.isolation.worktree_path}
                    </div>
                  </div>
                  <div>
                    <div className="text-[11px] text-[#8a877f]">
                      Linked Sibling Worktrees ({data.isolation.linked_worktrees?.length ?? 0})
                    </div>
                    {data.isolation.linked_worktrees?.length ? (
                      <ul className="font-mono-code mt-1 space-y-1 text-[11px] text-[#57554e]">
                        {data.isolation.linked_worktrees.map((lw) => (
                          <li key={lw} className="break-all">
                            {lw}
                          </li>
                        ))}
                      </ul>
                    ) : (
                      <div className="mt-0.5 text-[11px] text-[#8a877f]">None declared in pipeline.yaml</div>
                    )}
                  </div>
                  <div>
                    <div className="text-[11px] text-[#8a877f]">Rootless Container Runtime</div>
                    <div className="font-mono-code mt-0.5 text-[11px] text-[#57554e]">
                      {data.isolation.rootless_docker_host || 'No rootless socket detected (host docker.sock blocked)'}
                    </div>
                  </div>
                  <div>
                    <div className="text-[11px] text-[#8a877f]">Native PreToolUse Guard Hook</div>
                    <div className="font-mono-code mt-0.5 break-all text-[11px] text-[#0e6b44]">
                      {data.isolation.guard_hook_path || '.claude/settings.local.json (wired on isolated spawn)'}
                    </div>
                  </div>
                </div>

                <div className="space-y-3 rounded-xl border border-[#e5e3dc] bg-white p-4 text-xs">
                  <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    <Lock className="h-3.5 w-3.5 text-[#d9481e]" />
                    Secret Exclusions &amp; Scrubbed Environment
                  </div>
                  <div>
                    <div className="text-[11px] text-[#8a877f]">Excluded Host Paths</div>
                    <div className="mt-1.5 flex flex-wrap gap-1.5">
                      {(data.isolation.excluded_secret_paths ?? []).map((p) => (
                        <span
                          key={p}
                          className="font-mono-code rounded border border-[#fecaca] bg-[#fef2f2] px-1.5 py-0.5 text-[10px] text-[#b91c1c]"
                        >
                          {p}
                        </span>
                      ))}
                    </div>
                  </div>
                  <div>
                    <div className="text-[11px] text-[#8a877f]">
                      Scrubbed Host Env Keys ({data.isolation.scrubbed_env_keys?.length ?? 0})
                    </div>
                    {data.isolation.scrubbed_env_keys?.length ? (
                      <div className="mt-1.5 flex flex-wrap gap-1.5">
                        {data.isolation.scrubbed_env_keys.map((k) => (
                          <span
                            key={k}
                            className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]"
                          >
                            {k}
                          </span>
                        ))}
                      </div>
                    ) : (
                      <div className="mt-0.5 text-[11px] text-[#8a877f]">
                        Zero sensitive parent env keys present in process environment.
                      </div>
                    )}
                  </div>
                </div>
              </div>

              {/* Interactive Guardrail Policy Evaluator */}
              <div className="space-y-3 rounded-xl border border-[#e5e3dc] bg-white p-4 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">
                    Command Approval Guardrails ({data.isolation.approval_patterns?.length ?? 0} active rules)
                  </div>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {(data.isolation.approval_patterns ?? []).map((pat) => (
                    <span
                      key={pat}
                      className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 text-[10px] text-[#57554e]"
                    >
                      {pat}
                    </span>
                  ))}
                </div>

                {!readOnly && (
                  <div className="flex flex-col gap-2 border-t border-[#e5e3dc] pt-3 sm:flex-row sm:items-center">
                    <input
                      value={policyCmd}
                      onChange={(e) => setPolicyCmd(e.target.value)}
                      placeholder="Test command against policy (e.g. git push --force origin main)"
                      className="font-mono-code flex-1 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110] placeholder:text-[#8a877f] focus:border-[#111110] focus:bg-white focus:outline-none"
                    />
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        disabled={busy || !policyCmd.trim()}
                        onClick={() => void handlePolicyCheck(false)}
                        className="min-h-[38px] whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
                      >
                        Dry-Run Policy
                      </button>
                      <button
                        type="button"
                        disabled={busy || !policyCmd.trim()}
                        onClick={() => void handlePolicyCheck(true)}
                        className="min-h-[38px] whitespace-nowrap rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                      >
                        Enforce Gate
                      </button>
                    </div>
                  </div>
                )}

                {policyResult && (
                  <div
                    className={`rounded-lg border px-3 py-2 text-xs ${
                      policyResult.decision.requires_approval
                        ? 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]'
                        : 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]'
                    }`}
                  >
                    <span className="font-semibold">
                      {policyResult.decision.requires_approval ? 'Blocked — Approval Required:' : 'Allowed:'}
                    </span>{' '}
                    {policyResult.decision.reason || 'Command permitted within isolated worktree sandbox.'}
                  </div>
                )}
              </div>

              {/* Safe Worktree Teardown */}
              {!readOnly && (
                <div className="flex flex-col justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-white p-4 text-xs sm:flex-row sm:items-center">
                  <div>
                    <div className="font-semibold text-[#111110]">Safe Worktree &amp; Compose Teardown</div>
                    <p className="mt-0.5 text-[11px] text-[#57554e]">
                      Halts the session and Compose stack, releases ports {data.isolation.port_base}–{data.isolation.port_end}, and removes the Git worktree (refusing dirty trees unless forced).
                    </p>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    {teardownDirty && (
                      <>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void handleCheckpoint()}
                          className="min-h-[38px] whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
                        >
                          Checkpoint WIP First
                        </button>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void handleTeardown(true)}
                          className="min-h-[38px] whitespace-nowrap rounded-lg bg-[#b91c1c] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#991b1b] sm:min-h-0"
                        >
                          Force Teardown
                        </button>
                      </>
                    )}
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleTeardown(false)}
                      className="min-h-[38px] whitespace-nowrap rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3 py-1.5 text-xs font-medium text-[#b91c1c] hover:bg-[#fee2e2] disabled:opacity-50 sm:min-h-0"
                    >
                      Tear Down Worktree
                    </button>
                  </div>
                </div>
              )}
            </>
          ) : (
            <div className="rounded-xl border border-[#e5e3dc] bg-white p-6 text-center text-xs text-[#8a877f]">
              Isolation manifest unavailable for this run.
            </div>
          )}
        </div>
      )}

      {/* Tab 4: Canonical Handoff Bundle */}
      {subTab === 'handoff' && (
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          {data.handoff_markdown ? (
            <pre className="font-mono-code whitespace-pre-wrap text-xs leading-relaxed text-[#111110]">
              {data.handoff_markdown}
            </pre>
          ) : (
            <p className="py-6 text-center text-xs text-[#8a877f]">
              No model switch or rate-limit failover has occurred on this run yet. Trigger “Switch to {altRunner}” above to generate a deterministic local handoff bundle.
            </p>
          )}
        </div>
      )}

      {terminalOpen && (
        <TerminalDrawer
          runId={run.id}
          title={`${run.repo} · ${run.branch}`}
          onClose={() => setTerminalOpen(false)}
        />
      )}
    </div>
  );
}
