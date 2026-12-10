import { Check, ChevronDown, Copy, ExternalLink, Play, Sparkles, Terminal } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import type { HandoffBundle, HarnessCatalog } from '../types';

interface Props {
  handoff?: HandoffBundle;
  catalog?: HarnessCatalog | null;
  label?: string;
  compact?: boolean;
  repo?: string;
  workdir?: string;
  taskId?: string;
  runId?: string;
  title?: string;
  promptBrief?: string;
  onDispatchManaged?: (runnerId: string) => void;
}

export function OpenInHarnessPopover({
  handoff,
  catalog,
  label = 'Open in AGY',
  compact = false,
  repo,
  workdir,
  taskId,
  runId,
  title,
  promptBrief,
  onDispatchManaged,
}: Props) {
  const [open, setOpen] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const rootRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const onDocClick = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onDocClick);
    window.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDocClick);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  // Build deterministic fallback bundle whenever a caller passes raw repo/workdir/title.
  const effectiveDir = handoff?.workdir || workdir || '';
  const effectiveBrief =
    handoff?.prompt_brief ||
    promptBrief ||
    [taskId ? `Task ${taskId}` : '', title || '', repo ? `in ${repo}` : '']
      .filter(Boolean)
      .join(' — ') ||
    'Follow AGENTS.md and .darkfactory/architecture.md inside declared scope_paths.';
  const safePrompt = effectiveBrief.replace(/"/g, "'").slice(0, 200);
  const cdPrefix = effectiveDir ? `cd "${effectiveDir}" && ` : '';

  const commands = {
    agy: handoff?.commands?.agy || `${cdPrefix}agy --prompt "${safePrompt}"`,
    pi: handoff?.commands?.pi || `${cdPrefix}pi "${safePrompt}"`,
    pi_json: handoff?.commands?.pi_json || `${cdPrefix}pi --mode json "${safePrompt}"`,
    claude: handoff?.commands?.claude || `${cdPrefix}claude "${safePrompt}"`,
    codex: handoff?.commands?.codex || `${cdPrefix}codex "${safePrompt}"`,
    opencode: handoff?.commands?.opencode || `${cdPrefix}opencode run "${safePrompt}"`,
    attach:
      handoff?.commands?.attach ||
      (runId ? `herdr attach ${runId}` : effectiveDir ? `${cdPrefix}jj log -r 'ancestors(@, 5)'` : ''),
  };

  const deepLinks = {
    agy: handoff?.deep_links?.agy || (effectiveDir ? `antigravity://file${effectiveDir}` : ''),
    vscode: handoff?.deep_links?.vscode || (effectiveDir ? `vscode://file${effectiveDir}` : ''),
    cursor: handoff?.deep_links?.cursor || (effectiveDir ? `cursor://file${effectiveDir}` : ''),
  };

  const isInstalled = (bin: string) =>
    Boolean(catalog?.harnesses.find((h) => h.binary === bin)?.installed);

  const copyText = (key: string, text: string) => {
    void navigator.clipboard?.writeText(text).catch(() => {});
    setCopiedKey(key);
    window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1800);
  };

  const rows: Array<{
    key: string;
    runnerId: string;
    name: string;
    hint: string;
    binary: string;
    cmd: string;
    deepLink?: string;
  }> = [
    {
      key: 'agy',
      runnerId: 'gemini-ultra',
      name: 'Antigravity (AGY)',
      hint: 'IDE deep-link + CLI prompt',
      binary: 'agy',
      cmd: commands.agy,
      deepLink: deepLinks.agy,
    },
    {
      key: 'pi',
      runnerId: 'pi',
      name: 'Pi Coding Agent (pi)',
      hint: 'Multi-provider terminal harness · reads AGENTS.md',
      binary: 'pi',
      cmd: commands.pi,
    },
    {
      key: 'claude',
      runnerId: 'claude-max',
      name: 'Claude Code (claude)',
      hint: 'Native PreToolUse guard hooks',
      binary: 'claude',
      cmd: commands.claude,
    },
    {
      key: 'codex',
      runnerId: 'codex',
      name: 'Codex CLI (codex)',
      hint: 'Autonomous sandboxed CLI',
      binary: 'codex',
      cmd: commands.codex,
    },
    {
      key: 'opencode',
      runnerId: 'opencode',
      name: 'OpenCode (opencode)',
      hint: 'Open-source multi-model TUI',
      binary: 'opencode',
      cmd: commands.opencode,
    },
  ];

  return (
    <div ref={rootRef} className="relative inline-block">
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          setOpen((v) => !v);
        }}
        className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-lg border border-[#d4d1c7] bg-white font-medium text-[#111110] transition hover:border-[#111110] hover:bg-[#faf9f6] ${
          compact ? 'min-h-[34px] px-2.5 py-1 text-[11px] sm:min-h-0' : 'min-h-[38px] px-3 py-1.5 text-xs sm:min-h-0'
        }`}
        aria-expanded={open}
        aria-label="Open in AGY, Pi, or agent harness"
      >
        <Sparkles className="h-3 w-3 text-[#d9481e]" />
        <span>{label}</span>
        <ChevronDown className="h-3 w-3 text-[#8a877f]" />
      </button>

      {open && (
        <div
          onClick={(e) => e.stopPropagation()}
          className="absolute right-0 z-40 mt-1.5 w-[340px] max-w-[calc(100vw-2rem)] overflow-hidden rounded-xl border border-[#d4d1c7] bg-white shadow-[0_18px_42px_rgba(17,17,16,0.14)]"
        >
          <div className="border-b border-[#e5e3dc] bg-[#faf9f6] px-3.5 py-2.5">
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-semibold text-[#111110]">Open in Harness or Tooling</span>
              <span className="font-mono-code text-[10px] text-[#8a877f]">
                {catalog?.jj_installed ? 'jj · git' : 'git worktree'}
              </span>
            </div>
            <p className="mt-0.5 line-clamp-2 text-[11px] text-[#57554e]">{effectiveBrief}</p>
          </div>

          <div className="divide-y divide-[#f0eee8]">
            {rows.map((row) => {
              const present = isInstalled(row.binary);
              return (
                <div key={row.key} className="px-3.5 py-2.5 transition hover:bg-[#faf9f6]">
                  <div className="flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span
                          className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                            present ? 'bg-[#10b981]' : 'bg-[#d4d1c7]'
                          }`}
                          title={present ? `${row.binary} detected on host` : `${row.binary} CLI snippet`}
                        />
                        <span className="truncate text-xs font-semibold text-[#111110]">{row.name}</span>
                      </div>
                      <div className="text-[10px] text-[#8a877f]">{row.hint}</div>
                    </div>

                    <div className="flex shrink-0 items-center gap-1">
                      {row.deepLink && (
                        <a
                          href={row.deepLink}
                          onClick={() => setOpen(false)}
                          className="inline-flex items-center gap-1 rounded-md bg-[#111110] px-2 py-1 text-[10px] font-medium text-[#faf9f6] hover:bg-[#2a2a28]"
                        >
                          Open <ExternalLink className="h-2.5 w-2.5" />
                        </a>
                      )}
                      {onDispatchManaged && (
                        <button
                          type="button"
                          onClick={() => {
                            onDispatchManaged(row.runnerId);
                            setOpen(false);
                          }}
                          title={`Dispatch isolated worktree using ${row.name}`}
                          className="inline-flex items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-[10px] font-medium text-[#111110] hover:border-[#111110]"
                        >
                          <Play className="h-2.5 w-2.5" />
                          Run
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => copyText(row.key, row.cmd)}
                        title={`Copy ${row.binary} command`}
                        className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-1 text-[10px] font-medium text-[#57554e] hover:text-[#111110]"
                      >
                        {copiedKey === row.key ? (
                          <>
                            <Check className="h-2.5 w-2.5 text-[#0e6b44]" /> Copied
                          </>
                        ) : (
                          <>
                            <Copy className="h-2.5 w-2.5" /> CLI
                          </>
                        )}
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>

          {/* Bottom quick actions: Remote Attach / Copy Architectural Brief */}
          <div className="flex items-center justify-between gap-2 border-t border-[#e5e3dc] bg-[#faf9f6] px-3.5 py-2">
            {commands.attach ? (
              <button
                type="button"
                onClick={() => copyText('attach', commands.attach)}
                className="font-mono-code inline-flex items-center gap-1 text-[10px] text-[#57554e] hover:text-[#111110]"
              >
                <Terminal className="h-3 w-3" />
                {copiedKey === 'attach' ? 'Copied command' : runId ? 'Copy herdr/tmux attach' : 'Copy jj log'}
              </button>
            ) : (
              <span />
            )}
            <button
              type="button"
              onClick={() => copyText('brief', effectiveBrief)}
              className="inline-flex items-center gap-1 text-[10px] font-medium text-[#111110] hover:underline"
            >
              {copiedKey === 'brief' ? 'Copied Brief' : 'Copy ADR Brief'}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
