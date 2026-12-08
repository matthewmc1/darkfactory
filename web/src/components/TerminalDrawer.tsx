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
        background: '#090b10',
        foreground: '#e5e9f0',
        cursor: '#818cf8',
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
      term.writeln(`\x1b[38;5;105m[darkfactory]\x1b[0m Attached to ${runId}`);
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
    <div className="fixed inset-0 z-50 flex flex-col bg-[#090b10]/95 backdrop-blur-sm">
      <div className="flex items-center justify-between border-b border-[#242b3a] bg-[#12161f] px-4 py-3">
        <div className="flex items-center gap-2 min-w-0">
          <TerminalIcon className="h-4 w-4 shrink-0 text-indigo-400" />
          <span className="truncate text-sm font-medium">{title}</span>
          <span
            className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
              status === 'connected'
                ? 'bg-emerald-500/15 text-emerald-300'
                : status === 'connecting'
                  ? 'bg-amber-500/15 text-amber-300'
                  : 'bg-rose-500/15 text-rose-300'
            }`}
          >
            {status}
          </span>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="rounded-lg border border-[#2c3547] p-1.5 text-slate-300 hover:bg-[#1d2331]"
          aria-label="Close terminal"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div ref={hostRef} className="flex-1 overflow-hidden p-2" />

      {/* Mobile thumb keybar */}
      <div className="safe-pb flex items-center gap-1.5 overflow-x-auto border-t border-[#242b3a] bg-[#12161f] px-3 py-2">
        {THUMB_KEYS.map((k) => (
          <button
            key={k.label}
            type="button"
            onClick={() => sendSeq(k.seq)}
            className="font-mono-code shrink-0 rounded-md border border-[#2c3547] bg-[#1a202d] px-3 py-1.5 text-xs font-medium text-slate-200 active:bg-indigo-600"
          >
            {k.label}
          </button>
        ))}
      </div>
    </div>
  );
}
