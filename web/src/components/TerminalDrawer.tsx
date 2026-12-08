import { FitAddon } from '@xterm/addon-fit';
import { Terminal } from '@xterm/xterm';
import { Terminal as TerminalIcon, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { wsURL } from '../api';

interface TerminalDrawerProps {
  runId: string;
  title: string;
  onClose: () => void;
}

const THUMB_KEYS: Array<{ label: string; seq: string }> = [
  { label: 'Esc', seq: '\x1b' },
  { label: 'Ctrl+C', seq: '\x03' },
  { label: 'Tab', seq: '\t' },
  { label: '↑', seq: '\x1b[A' },
  { label: '↓', seq: '\x1b[B' },
  { label: 'Enter', seq: '\r' },
  { label: 'git status', seq: 'git status -sb\r' },
];

export function TerminalDrawer({ runId, title, onClose }: TerminalDrawerProps) {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const [status, setStatus] = useState<'connecting' | 'connected' | 'closed'>('connecting');

  useEffect(() => {
    const container = hostRef.current;
    if (!container) return;

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: 'ui-monospace, SFMono-Regular, "SF Mono", Menlo, monospace',
      theme: {
        background: '#141413',
        foreground: '#f2f1ec',
        cursor: '#d9481e',
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(container);
    fit.fit();

    const ws = new WebSocket(wsURL(`/api/v1/runs/${encodeURIComponent(runId)}/pty/ws`));
    ws.binaryType = 'arraybuffer';
    wsRef.current = ws;

    ws.onopen = () => {
      setStatus('connected');
      term.writeln(`\x1b[38;5;209m[darkfactory]\x1b[0m Attached to ${runId}`);
    };
    ws.onmessage = (ev) => {
      if (ev.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(ev.data));
      } else if (typeof ev.data === 'string') {
        term.write(ev.data);
      }
    };
    ws.onclose = () => {
      setStatus('closed');
      term.writeln('\r\n\x1b[33m[disconnected]\x1b[0m');
    };

    const disp = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(new TextEncoder().encode(data));
      }
    });

    const onResize = () => fit.fit();
    window.addEventListener('resize', onResize);

    return () => {
      window.removeEventListener('resize', onResize);
      disp.dispose();
      ws.close();
      term.dispose();
    };
  }, [runId]);

  const sendSeq = (seq: string) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(new TextEncoder().encode(seq));
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex flex-col bg-[#faf9f6] sm:p-4 sm:bg-[#111110]/30 sm:backdrop-blur-[2px]">
      <div className="flex flex-1 flex-col overflow-hidden bg-white sm:mx-auto sm:w-full sm:max-w-5xl sm:rounded-xl sm:border sm:border-[#d4d1c7] sm:shadow-[0_24px_60px_rgba(17,17,16,0.2)]">
        <div className="flex items-center justify-between border-b border-[#e5e3dc] bg-[#faf9f6] px-4 py-3">
          <div className="flex min-w-0 items-center gap-2">
            <TerminalIcon className="h-4 w-4 shrink-0 text-[#57554e]" />
            <span className="font-mono-code truncate text-xs font-medium text-[#111110]">{title}</span>
            <span
              className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium ${
                status === 'connected'
                  ? 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]'
                  : status === 'connecting'
                    ? 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]'
                    : 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]'
              }`}
            >
              <span className={`h-1.5 w-1.5 rounded-full ${status === 'connected' ? 'bg-[#10b981]' : status === 'connecting' ? 'bg-[#d97706]' : 'bg-[#dc2626]'}`} />
              {status}
            </span>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-md border border-[#d4d1c7] bg-white p-1.5 text-[#57554e] hover:bg-[#f3f2ec] hover:text-[#111110]"
            aria-label="Close terminal"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* High-contrast terminal surface framed inside light UI */}
        <div ref={hostRef} className="flex-1 overflow-hidden bg-[#141413] p-2.5" />

        {/* Single-thumb mobile & quick command keybar */}
        <div className="safe-pb flex items-center gap-1.5 overflow-x-auto border-t border-[#e5e3dc] bg-[#faf9f6] px-3 py-2">
          {THUMB_KEYS.map((k) => (
            <button
              key={k.label}
              type="button"
              onClick={() => sendSeq(k.seq)}
              className="font-mono-code shrink-0 rounded-md border border-[#d4d1c7] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] active:bg-[#111110] active:text-[#faf9f6]"
            >
              {k.label}
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}
