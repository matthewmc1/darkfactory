import {
  ArrowLeft,
  ExternalLink,
  GitBranch,
  GitCommitHorizontal,
  Pause,
  Play,
  RefreshCw,
  Send,
  Share2,
  Square,
  Terminal as TerminalIcon,
  Trash2,
} from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api } from '../api';
import { TerminalDrawer } from '../components/TerminalDrawer';
import type { SessionInspectResp, ShareLinkRecord } from '../types';

interface SessionDetailViewProps {
  runId: string;
  readOnly: boolean;
  onBack: () => void;
  onRefresh: () => void;
}

type DetailTab = 'timeline' | 'diff' | 'handoff';

export function SessionDetailView({ runId, readOnly, onBack, onRefresh }: SessionDetailViewProps) {
  const [data, setData] = useState<SessionInspectResp | null>(null);
  const [shares, setShares] = useState<ShareLinkRecord[]>([]);
  const [subTab, setSubTab] = useState<DetailTab>('timeline');
  const [promptInput, setPromptInput] = useState('');
  const [squashMsg, setSquashMsg] = useState('');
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

  const handleSwitch = async () => {
    if (!data) return;
    const next = data.run.active_runner === 'claude-max' ? 'gemini-ultra' : 'claude-max';
    setError('');
    setBusy(true);
    try {
      const res = await api.switchModel(runId, next, 'Manual switch from web console');
      setNotice(`Switched to ${res.to_runner} (deterministic handoff written, task lease preserved).`);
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
                onClick={handleSwitch}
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
      <div className="flex items-center gap-1 border-b border-[#e5e3dc]">
        {(
          [
            { key: 'timeline', label: `Timeline (${data.turns?.length ?? 0})` },
            { key: 'diff', label: `Diff & Commits (${data.commits?.length ?? 0})` },
            { key: 'handoff', label: 'Model Handoff' },
          ] as const
        ).map((t) => (
          <button
            key={t.key}
            type="button"
            onClick={() => setSubTab(t.key)}
            className={`border-b-2 px-3.5 py-2 text-xs font-medium transition ${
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
          {!readOnly && (wipCount > 0 || (data.commits?.length ?? 0) > 0) && (
            <form
              onSubmit={handleSquash}
              className="flex flex-col gap-2 rounded-xl border border-[#e5e3dc] bg-white p-3.5 sm:flex-row sm:items-center"
            >
              <div className="text-xs font-medium text-[#111110]">
                Squash branch commits {wipCount > 0 ? `(${wipCount} WIP checkpoint)` : ''}
              </div>
              <input
                value={squashMsg}
                onChange={(e) => setSquashMsg(e.target.value)}
                placeholder="feat: clean PR commit message"
                className="flex-1 rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-1.5 text-xs text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
              />
              <button
                type="submit"
                disabled={busy || !squashMsg.trim()}
                className="rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] disabled:opacity-50"
              >
                Squash WIP
              </button>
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

      {/* Tab 3: Canonical Handoff Bundle */}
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
