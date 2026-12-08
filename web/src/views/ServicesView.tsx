import {
  ExternalLink,
  FileText,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Search,
  Square,
  Trash2,
  X,
} from 'lucide-react';
import { useState, type FormEvent } from 'react';
import { api } from '../api';
import type { ProbeSample, ServiceStatus } from '../types';

interface ServicesViewProps {
  services: ServiceStatus[];
  readOnly: boolean;
  onRefresh: () => void;
}

export function ServicesView({ services, readOnly, onRefresh }: ServicesViewProps) {
  const [logProject, setLogProject] = useState<string | null>(null);
  const [logs, setLogs] = useState('');
  const [logFilter, setLogFilter] = useState('');
  const [addOpen, setAddOpen] = useState(false);
  const [probing, setProbing] = useState(false);
  const [error, setError] = useState('');

  // Add Service Probe modal state
  const [name, setName] = useState('');
  const [kind, setKind] = useState<'staging' | 'preview' | 'external'>('staging');
  const [healthURL, setHealthURL] = useState('http://127.0.0.1:8080/healthz');
  const [previewURL, setPreviewURL] = useState('');
  const [composeProject, setComposeProject] = useState('');
  const [repo, setRepo] = useState('org/billing-api');

  const healthyCount = services.filter((s) => s.status === 'healthy').length;
  const startingCount = services.filter((s) => s.status === 'starting').length;
  const degradedCount = services.filter((s) => s.status === 'degraded').length;

  const reprobeAll = async () => {
    setProbing(true);
    setError('');
    try {
      await api.listServices(true);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Re-probe failed');
    } finally {
      setProbing(false);
    }
  };

  const viewLogs = async (project: string) => {
    setError('');
    try {
      const res = await api.serviceLogs(project);
      setLogProject(project);
      setLogs(res.logs || '(no logs yet)');
      setLogFilter('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to fetch logs');
    }
  };

  const composeAction = async (project: string, action: 'up' | 'down' | 'restart') => {
    setError('');
    try {
      if (action === 'up') await api.serviceUp(project);
      else if (action === 'down') await api.serviceDown(project);
      else await api.restartService(project);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : `Compose ${action} failed`);
    }
  };

  const handleAddProbe = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      await api.createServiceProbe({
        name: name.trim(),
        kind,
        health_url: healthURL.trim(),
        preview_url: previewURL.trim() || undefined,
        compose_project: composeProject.trim() || undefined,
        repo: repo.trim() || undefined,
      });
      setName('');
      setPreviewURL('');
      setComposeProject('');
      setAddOpen(false);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to register service');
    }
  };

  const removeProbe = async (id: string) => {
    setError('');
    try {
      await api.deleteServiceProbe(id);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to remove service');
    }
  };

  const filteredLogText = logFilter.trim()
    ? logs
        .split('\n')
        .filter((l) => l.toLowerCase().includes(logFilter.trim().toLowerCase()))
        .join('\n')
    : logs;

  return (
    <div className="space-y-4">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-3 border-b border-[#e5e3dc] pb-4">
        <div>
          <h1 className="text-xl font-semibold tracking-[-0.03em] text-[#111110]">Services</h1>
          <p className="mt-0.5 text-xs text-[#57554e]">
            Live Rootless Docker Compose worktree previews, staging stacks, and custom health probes.
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={probing}
            onClick={reprobeAll}
            className="inline-flex items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${probing ? 'animate-spin' : ''}`} />
            Re-probe
          </button>
          {!readOnly && (
            <button
              type="button"
              onClick={() => setAddOpen(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28]"
            >
              <Plus className="h-3.5 w-3.5" />
              Register Service
            </button>
          )}
        </div>
      </div>

      {/* Summary Strip */}
      <div className="grid grid-cols-3 gap-2.5 sm:max-w-md">
        <div className="rounded-lg border border-[#e5e3dc] bg-white px-3 py-2">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Healthy</div>
          <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#0e6b44]">{healthyCount}</div>
        </div>
        <div className="rounded-lg border border-[#e5e3dc] bg-white px-3 py-2">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Starting</div>
          <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#9a4d09]">{startingCount}</div>
        </div>
        <div className="rounded-lg border border-[#e5e3dc] bg-white px-3 py-2">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Degraded</div>
          <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#b91c1c]">{degradedCount}</div>
        </div>
      </div>

      {error && (
        <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2.5 text-xs text-[#b91c1c]">
          {error}
        </div>
      )}

      {/* Clean Architectural Service Rows */}
      <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
        {services.map((svc) => (
          <div key={svc.id} className="p-4 transition hover:bg-[#faf9f6]">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className={`h-2 w-2 shrink-0 rounded-full ${statusDot(svc.status)}`} />
                  <h2 className="truncate text-sm font-semibold text-[#111110]">{svc.name}</h2>
                  <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] uppercase text-[#57554e]">
                    {svc.kind}
                  </span>
                  <span className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${statusBadge(svc.status)}`}>
                    {svc.status}
                  </span>
                </div>

                <div className="font-mono-code mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[#8a877f]">
                  {svc.compose_project && <span>project: {svc.compose_project}</span>}
                  <span>containers: {svc.containers}</span>
                  {svc.http_code ? <span>HTTP {svc.http_code}</span> : null}
                  {svc.latency_ms ? <span className="tabular-nums text-[#111110]">{svc.latency_ms}ms</span> : null}
                </div>

                {/* Container Breakdown Pills */}
                {svc.container_list && svc.container_list.length > 0 && (
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {svc.container_list.map((c) => (
                      <span
                        key={c.name}
                        className="font-mono-code inline-flex items-center gap-1 rounded border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 text-[10px] text-[#57554e]"
                      >
                        <span className={`h-1.5 w-1.5 rounded-full ${c.state === 'running' ? 'bg-[#10b981]' : 'bg-[#d97706]'}`} />
                        {c.service || c.name} ({c.state})
                      </span>
                    ))}
                  </div>
                )}
              </div>

              {/* Latency Sparkline + Controls */}
              <div className="flex flex-wrap items-center gap-3">
                {svc.history && svc.history.length > 1 && <LatencySparkline samples={svc.history} />}

                <div className="flex flex-wrap items-center gap-1.5">
                  {svc.preview_url && (
                    <a
                      href={svc.preview_url}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex min-h-[38px] items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2.5 py-1 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
                    >
                      <ExternalLink className="h-3 w-3" /> Preview
                    </a>
                  )}
                  {svc.compose_project && (
                    <>
                      <button
                        type="button"
                        onClick={() => viewLogs(svc.compose_project)}
                        className="inline-flex min-h-[38px] items-center gap-1 rounded-md border border-[#d4d1c7] bg-white px-2.5 py-1 text-xs font-medium text-[#57554e] hover:bg-[#f3f2ec] hover:text-[#111110] sm:min-h-0"
                      >
                        <FileText className="h-3 w-3" /> Logs
                      </button>
                      {!readOnly && (
                        <>
                          <button
                            type="button"
                            onClick={() => composeAction(svc.compose_project, 'up')}
                            title="Compose up -d"
                            className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-md border border-[#e5e3dc] bg-white p-1.5 text-[#57554e] hover:bg-[#f3f2ec] hover:text-[#0e6b44] sm:min-h-0 sm:min-w-0"
                          >
                            <Play className="h-3 w-3" />
                          </button>
                          <button
                            type="button"
                            onClick={() => composeAction(svc.compose_project, 'restart')}
                            title="Compose restart"
                            className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-md border border-[#e5e3dc] bg-white p-1.5 text-[#57554e] hover:bg-[#f3f2ec] hover:text-[#111110] sm:min-h-0 sm:min-w-0"
                          >
                            <RotateCw className="h-3 w-3" />
                          </button>
                          <button
                            type="button"
                            onClick={() => composeAction(svc.compose_project, 'down')}
                            title="Compose down"
                            className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-md border border-[#e5e3dc] bg-white p-1.5 text-[#57554e] hover:bg-[#fef2f2] hover:text-[#b91c1c] sm:min-h-0 sm:min-w-0"
                          >
                            <Square className="h-3 w-3" />
                          </button>
                        </>
                      )}
                    </>
                  )}
                  {!readOnly && svc.removable && (
                    <button
                      type="button"
                      onClick={() => removeProbe(svc.id)}
                      title="Remove custom probe"
                      aria-label="Remove custom probe"
                      className="inline-flex min-h-[38px] min-w-[38px] items-center justify-center rounded-md border border-transparent p-1.5 text-[#8a877f] hover:border-[#fecaca] hover:bg-[#fef2f2] hover:text-[#b91c1c] sm:min-h-0 sm:min-w-0"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              </div>
            </div>
          </div>
        ))}

        {services.length === 0 && (
          <div className="bg-paper-dots px-6 py-12 text-center text-xs text-[#8a877f]">
            No services registered yet. Click “Register Service” or launch a worktree with Compose.
          </div>
        )}
      </div>

      {/* Filterable Log Console Drawer */}
      {logProject && (
        <div className="overflow-hidden rounded-xl border border-[#d4d1c7] bg-white">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[#e5e3dc] bg-[#faf9f6] px-4 py-2.5">
            <span className="font-mono-code text-xs font-semibold text-[#111110]">
              logs · {logProject}
            </span>
            <div className="flex items-center gap-2">
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3 w-3 -translate-y-1/2 text-[#8a877f]" />
                <input
                  value={logFilter}
                  onChange={(e) => setLogFilter(e.target.value)}
                  placeholder="Filter lines..."
                  className="rounded-md border border-[#d4d1c7] bg-white py-1 pr-2.5 pl-7 text-xs text-[#111110] focus:border-[#111110] focus:outline-none"
                />
              </div>
              <button
                type="button"
                onClick={() => viewLogs(logProject)}
                className="rounded-md border border-[#d4d1c7] bg-white px-2 py-1 text-xs text-[#57554e] hover:bg-[#f3f2ec]"
              >
                Refresh
              </button>
              <button
                type="button"
                onClick={() => setLogProject(null)}
                className="rounded-md p-1 text-[#8a877f] hover:text-[#111110]"
                aria-label="Close logs"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>
          <pre className="font-mono-code max-h-72 overflow-auto bg-[#141413] p-4 text-[11px] leading-relaxed text-[#ecebe4]">
            {filteredLogText || '(no matching log lines)'}
          </pre>
        </div>
      )}

      {/* Register Custom Service Modal */}
      {addOpen && (
        <div
          className="fixed inset-0 z-50 flex items-end justify-center bg-[#111110]/25 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
          onClick={() => setAddOpen(false)}
        >
          <div
            className="w-full max-w-md rounded-t-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_24px_60px_rgba(17,17,16,0.16)] sm:rounded-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between border-b border-[#e5e3dc] pb-3">
              <h2 className="text-[15px] font-semibold text-[#111110]">Register Connected Service</h2>
              <button type="button" onClick={() => setAddOpen(false)} className="text-[#8a877f] hover:text-[#111110]">
                <X className="h-4 w-4" />
              </button>
            </div>
            <form onSubmit={handleAddProbe} className="space-y-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Service Name</label>
                <input
                  required
                  placeholder="e.g. payments-api (staging)"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-sm text-[#111110] focus:border-[#111110] focus:bg-white focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Kind</label>
                  <select
                    value={kind}
                    onChange={(e) => setKind(e.target.value as 'staging' | 'preview' | 'external')}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="staging">Staging</option>
                    <option value="preview">Preview</option>
                    <option value="external">External</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Repo</label>
                  <input
                    value={repo}
                    onChange={(e) => setRepo(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Health Check URL</label>
                <input
                  required
                  value={healthURL}
                  onChange={(e) => setHealthURL(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Compose Project (optional)</label>
                  <input
                    placeholder="staging-payments"
                    value={composeProject}
                    onChange={(e) => setComposeProject(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Preview URL (optional)</label>
                  <input
                    placeholder="https://..."
                    value={previewURL}
                    onChange={(e) => setPreviewURL(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
              </div>
              <div className="flex justify-end gap-2 border-t border-[#e5e3dc] pt-3">
                <button
                  type="button"
                  onClick={() => setAddOpen(false)}
                  className="rounded-lg border border-[#d4d1c7] px-3.5 py-2 text-xs font-medium text-[#57554e]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className="rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6]"
                >
                  Save & Probe
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}

function LatencySparkline({ samples }: { samples: ProbeSample[] }) {
  const max = Math.max(10, ...samples.map((s) => s.latency_ms));
  const width = 88;
  const height = 22;
  const step = samples.length > 1 ? width / (samples.length - 1) : width;
  const points = samples
    .map((s, idx) => {
      const x = (idx * step).toFixed(1);
      const y = (height - 2 - (Math.min(s.latency_ms, max) / max) * (height - 4)).toFixed(1);
      return `${x},${y}`;
    })
    .join(' ');
  const latestHealthy = samples[samples.length - 1]?.status === 'healthy';
  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      className="shrink-0 overflow-visible"
      aria-label="Latency trend"
    >
      <polyline
        fill="none"
        stroke={latestHealthy ? '#0e6b44' : '#d9481e'}
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        points={points}
      />
    </svg>
  );
}

function statusDot(status: ServiceStatus['status']): string {
  switch (status) {
    case 'healthy':
      return 'bg-[#10b981]';
    case 'starting':
      return 'bg-[#d97706]';
    case 'degraded':
      return 'bg-[#dc2626]';
    default:
      return 'bg-[#a8a59d]';
  }
}

function statusBadge(status: ServiceStatus['status']): string {
  switch (status) {
    case 'healthy':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'starting':
      return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
    case 'degraded':
      return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
    default:
      return 'border-[#e5e3dc] bg-[#f3f2ec] text-[#57554e]';
  }
}
