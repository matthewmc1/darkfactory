import { ExternalLink, FileText, RotateCw, Server } from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import type { ServiceStatus } from '../types';

interface ServicesViewProps {
  services: ServiceStatus[];
  readOnly: boolean;
  onRefresh: () => void;
}

export function ServicesView({ services, readOnly, onRefresh }: ServicesViewProps) {
  const [logProject, setLogProject] = useState<string | null>(null);
  const [logs, setLogs] = useState('');
  const [error, setError] = useState('');

  const viewLogs = async (project: string) => {
    setError('');
    try {
      const res = await api.serviceLogs(project);
      setLogProject(project);
      setLogs(res.logs || '(no logs yet)');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to fetch logs');
    }
  };

  const restart = async (project: string) => {
    setError('');
    try {
      await api.restartService(project);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Restart failed');
    }
  };

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold tracking-tight">Connected Compose Services & Previews</h1>
        <p className="text-xs text-slate-400">
          Live health of isolated Rootless Docker Compose worktree previews and shared host staging stacks.
        </p>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-500/40 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-200">
          {error}
        </div>
      )}

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        {services.map((svc) => (
          <div key={svc.id} className="rounded-2xl border border-[#242b3a] bg-[#12161f] p-4">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <Server className="h-4 w-4 shrink-0 text-indigo-400" />
                <span className="truncate text-sm font-semibold text-white">{svc.name}</span>
              </div>
              <span className={`shrink-0 rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${statusBadge(svc.status)}`}>
                {svc.status}
              </span>
            </div>

            <div className="font-mono-code mt-2 flex flex-wrap items-center gap-3 text-[11px] text-slate-400">
              <span>{svc.kind}</span>
              <span>project: {svc.compose_project}</span>
              <span>containers: {svc.containers}</span>
              {svc.latency_ms !== undefined && svc.latency_ms > 0 && <span>{svc.latency_ms}ms</span>}
            </div>

            <div className="mt-3 flex flex-wrap items-center gap-2">
              {svc.preview_url && (
                <a
                  href={svc.preview_url}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-2.5 py-1.5 text-xs font-medium text-emerald-200 hover:bg-emerald-500/20"
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                  Open Preview
                </a>
              )}
              <button
                type="button"
                onClick={() => viewLogs(svc.compose_project)}
                className="inline-flex items-center gap-1 rounded-lg border border-[#2c3547] px-2.5 py-1.5 text-xs text-slate-300 hover:bg-[#1a202d]"
              >
                <FileText className="h-3.5 w-3.5" />
                Logs
              </button>
              {!readOnly && (
                <button
                  type="button"
                  onClick={() => restart(svc.compose_project)}
                  className="inline-flex items-center gap-1 rounded-lg border border-[#2c3547] px-2.5 py-1.5 text-xs text-slate-300 hover:bg-[#1a202d]"
                >
                  <RotateCw className="h-3.5 w-3.5" />
                  Restart
                </button>
              )}
            </div>
          </div>
        ))}

        {services.length === 0 && (
          <div className="col-span-full rounded-2xl border border-[#242b3a] bg-[#12161f] p-8 text-center text-xs text-slate-400">
            No preview or staging Compose stacks discovered yet.
          </div>
        )}
      </div>

      {logProject && (
        <div className="rounded-2xl border border-[#242b3a] bg-[#090b10] p-4">
          <div className="mb-2 flex items-center justify-between">
            <span className="font-mono-code text-xs font-semibold text-indigo-300">
              logs · {logProject}
            </span>
            <button
              type="button"
              onClick={() => setLogProject(null)}
              className="text-xs text-slate-400 hover:text-white"
            >
              Close
            </button>
          </div>
          <pre className="font-mono-code max-h-72 overflow-auto text-[11px] leading-relaxed text-slate-300">
            {logs}
          </pre>
        </div>
      )}
    </div>
  );
}

function statusBadge(status: ServiceStatus['status']): string {
  switch (status) {
    case 'healthy':
      return 'bg-emerald-500/20 text-emerald-300';
    case 'starting':
      return 'bg-amber-500/20 text-amber-200';
    case 'degraded':
      return 'bg-rose-500/20 text-rose-200';
    default:
      return 'bg-slate-700/50 text-slate-300';
  }
}
