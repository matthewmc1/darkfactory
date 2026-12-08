import {
  ArrowLeft,
  ExternalLink,
  GitBranch,
  RefreshCw,
  Send,
  Share2,
  Square,
  Terminal as TerminalIcon,
} from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { api } from '../api';
import { TerminalDrawer } from '../components/TerminalDrawer';
import type { SessionInspectResp } from '../types';

interface SessionDetailViewProps {
  runId: string;
  readOnly: boolean;
  onBack: () => void;
  onRefresh: () => void;
}

export function SessionDetailView({ runId, readOnly, onBack, onRefresh }: SessionDetailViewProps) {
  const [data, setData] = useState<SessionInspectResp | null>(null);
  const [promptInput, setPromptInput] = useState('');
  const [terminalOpen, setTerminalOpen] = useState(false);
  const [shareURL, setShareURL] = useState('');
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');

  const load = async () => {
    try {
      const resp = await api.inspectRun(runId);
      setData(resp);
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
    try {
      await api.sendInput(runId, promptInput + '\n');
      setPromptInput('');
      setNotice('Sent instruction to active session.');
      void load();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to send input');
    }
  };

  const handleSwitch = async () => {
    if (!data) return;
    const next = data.run.active_runner === 'claude-max' ? 'gemini-ultra' : 'claude-max';
    setError('');
    try {
      const res = await api.switchModel(runId, next, 'Manual switch from PWA');
      setNotice(`Switched to ${res.to_runner} (handoff written, lease preserved).`);
      void load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Model switch failed');
    }
  };

  const handleShare = async () => {
    setError('');
    try {
      const res = await api.createShare(runId);
      setShareURL(res.share_url);
      if (navigator.clipboard) {
        await navigator.clipboard.writeText(res.share_url).catch(() => {});
      }
      setNotice('Created read-only tailnet share link (copied if supported).');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Share link creation failed');
    }
  };

  const handleStop = async () => {
    setError('');
    try {
      await api.stopRun(runId);
      setNotice('Run stopped and port slot released.');
      void load();
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Stop failed');
    }
  };

  if (!data) {
    return (
      <div className="space-y-3">
        <button type="button" onClick={onBack} className="inline-flex items-center gap-1.5 text-xs text-slate-400 hover:text-white">
          <ArrowLeft className="h-3.5 w-3.5" /> Back
        </button>
        <div className="rounded-2xl border border-[#242b3a] bg-[#12161f] p-6 text-sm text-slate-400">
          {error || 'Loading session...'}
        </div>
      </div>
    );
  }

  const { run } = data;
  const altRunner = run.active_runner === 'claude-max' ? 'Gemini Ultra' : 'Claude Max';

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-400 hover:text-white"
        >
          <ArrowLeft className="h-3.5 w-3.5" /> Back to Sessions
        </button>

        <div className="flex flex-wrap items-center gap-2">
          {run.preview_url && (
            <a
              href={run.preview_url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1.5 rounded-lg border border-[#2c3547] bg-[#12161f] px-3 py-1.5 text-xs font-medium text-emerald-300 hover:bg-[#1a202d]"
            >
              <ExternalLink className="h-3.5 w-3.5" />
              Preview
            </a>
          )}
          {!readOnly && (
            <>
              <button
                type="button"
                onClick={handleSwitch}
                className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 py-1.5 text-xs font-medium text-indigo-200 hover:bg-indigo-500/25"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                Switch to {altRunner}
              </button>
              <button
                type="button"
                onClick={() => setTerminalOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#2c3547] bg-[#181d28] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#232a3a]"
              >
                <TerminalIcon className="h-3.5 w-3.5 text-cyan-400" />
                Live Terminal
              </button>
              <button
                type="button"
                onClick={handleShare}
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#2c3547] px-2.5 py-1.5 text-xs text-slate-300 hover:bg-[#1a202d]"
              >
                <Share2 className="h-3.5 w-3.5" />
                Share
              </button>
              <button
                type="button"
                onClick={handleStop}
                className="inline-flex items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1.5 text-xs text-rose-200 hover:bg-rose-500/20"
              >
                <Square className="h-3 w-3" />
                Stop
              </button>
            </>
          )}
        </div>
      </div>

      {/* Metadata Header */}
      <div className="rounded-2xl border border-[#242b3a] bg-[#12161f] p-4">
        <div className="flex flex-wrap items-center gap-2">
          <span className="rounded-full bg-indigo-500/20 px-2.5 py-0.5 text-[11px] font-semibold text-indigo-200">
            {run.active_runner} · {run.active_model}
          </span>
          <span className="rounded-full bg-[#1d2331] px-2.5 py-0.5 text-[11px] font-medium text-slate-300">
            {run.state}
          </span>
          <span className="font-mono-code text-[11px] text-slate-400">
            backend: {run.backend} · port {run.port_base}
          </span>
        </div>
        <h1 className="mt-2 text-base font-semibold text-white">{run.title}</h1>
        <p className="font-mono-code mt-1 inline-flex items-center gap-1.5 text-xs text-slate-400">
          <GitBranch className="h-3.5 w-3.5 text-emerald-400" />
          {run.repo} @ {run.branch}
        </p>
        <p className="mt-2 text-xs text-slate-300">{run.prompt}</p>
      </div>

      {notice && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-3.5 py-2 text-xs text-emerald-200">
          {notice}
        </div>
      )}
      {shareURL && (
        <div className="font-mono-code break-all rounded-xl border border-[#2c3547] bg-[#0b0d11] px-3 py-2 text-xs text-indigo-300">
          Read-only link: {shareURL}
        </div>
      )}
      {error && (
        <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2 text-xs text-rose-200">
          {error}
        </div>
      )}

      {/* Diff Summary */}
      {data.diff_stat && (
        <div className="rounded-2xl border border-[#242b3a] bg-[#12161f] p-4">
          <h2 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-400">
            Worktree Diff Summary
          </h2>
          <pre className="font-mono-code overflow-x-auto rounded-lg bg-[#090b10] p-3 text-xs text-slate-300">
            {data.diff_stat}
          </pre>
        </div>
      )}

      {/* Semantic Timeline */}
      <div className="rounded-2xl border border-[#242b3a] bg-[#12161f] p-4">
        <h2 className="mb-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
          Semantic Activity Timeline
        </h2>
        {data.turns && data.turns.length > 0 ? (
          <div className="space-y-2.5">
            {data.turns.map((turn, idx) => (
              <div key={idx} className="rounded-xl border border-[#242b3a] bg-[#0e1118] p-3">
                <div className="flex items-center justify-between text-[11px] text-slate-400">
                  <span className="font-semibold text-indigo-300">
                    {turn.role} {turn.tool_name ? `· ${turn.tool_name}` : ''}
                  </span>
                  <span>{turn.runner}</span>
                </div>
                <p className="mt-1 text-xs text-slate-200">{turn.summary}</p>
              </div>
            ))}
          </div>
        ) : (
          <p className="text-xs text-slate-500">
            No structured transcript turns parsed yet. Open Live Terminal to watch raw output.
          </p>
        )}
      </div>

      {/* Quick steering input */}
      {!readOnly && (
        <form onSubmit={handleSend} className="flex gap-2">
          <input
            value={promptInput}
            onChange={(e) => setPromptInput(e.target.value)}
            placeholder="Send steering instruction to agent..."
            className="flex-1 rounded-xl border border-[#2c3547] bg-[#12161f] px-3.5 py-2.5 text-sm text-white focus:border-indigo-500 focus:outline-none"
          />
          <button
            type="submit"
            className="inline-flex items-center gap-1.5 rounded-xl bg-indigo-500 px-4 py-2.5 text-xs font-semibold text-white hover:bg-indigo-400"
          >
            <Send className="h-3.5 w-3.5" />
            Send
          </button>
        </form>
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
