import {
  Activity,
  ArrowUpRight,
  CheckCircle2,
  Clock,
  ExternalLink,
  FileText,
  GitCommitHorizontal,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  RotateCw,
  Search,
  Square,
  Trash2,
  X,
} from 'lucide-react';
import { useMemo, useState, type FormEvent } from 'react';
import { api } from '../api';
import { PageHeader } from '../components/ui';
import type { FactoryProject, ProbeSample, Rollout, RolloutEvent, ServiceStatus } from '../types';

interface ServicesViewProps {
  services: ServiceStatus[];
  rollouts: Rollout[];
  rolloutEvents: RolloutEvent[];
  projects: FactoryProject[];
  activeClient?: string;
  readOnly: boolean;
  onRefresh: () => void;
}

export function ServicesView({
  services,
  rollouts,
  rolloutEvents,
  projects,
  activeClient = '',
  readOnly,
  onRefresh,
}: ServicesViewProps) {
  const [repoFilter, setRepoFilter] = useState('');
  const [logProject, setLogProject] = useState<string | null>(null);
  const [logs, setLogs] = useState('');
  const [logFilter, setLogFilter] = useState('');
  const [addOpen, setAddOpen] = useState(false);
  const [rolloutOpen, setRolloutOpen] = useState(false);
  const [probing, setProbing] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [error, setError] = useState('');

  // Add Service Probe modal state
  const [name, setName] = useState('');
  const [kind, setKind] = useState<'staging' | 'preview' | 'external'>('staging');
  const [healthURL, setHealthURL] = useState('http://127.0.0.1:8080/healthz');
  const [previewURL, setPreviewURL] = useState('');
  const [composeProject, setComposeProject] = useState('');
  const [repo, setRepo] = useState(projects[0]?.name || 'org/billing-api');

  // New Rollout modal state
  const [relRepo, setRelRepo] = useState(projects[0]?.name || 'matthewmc1/darkfactory');
  const [relVersion, setRelVersion] = useState('v0.5.0');
  const [relStage, setRelStage] = useState<'preview' | 'staging' | 'production'>('preview');
  const [relSHA, setRelSHA] = useState('');
  const [relSummary, setRelSummary] = useState('');

  const allRepos = useMemo(() => {
    const s = new Set<string>();
    projects.forEach((p) => s.add(p.name));
    rollouts.forEach((r) => s.add(r.repo_name));
    services.forEach((sv) => {
      if (sv.repo) s.add(sv.repo);
    });
    return Array.from(s).sort();
  }, [projects, rollouts, services]);

  const filteredServices = useMemo(
    () => (repoFilter ? services.filter((s) => !s.repo || s.repo === repoFilter) : services),
    [services, repoFilter],
  );
  const filteredRollouts = useMemo(
    () => (repoFilter ? rollouts.filter((r) => r.repo_name === repoFilter) : rollouts),
    [rollouts, repoFilter],
  );
  const filteredEvents = useMemo(
    () => (repoFilter ? rolloutEvents.filter((e) => e.repo_name === repoFilter) : rolloutEvents),
    [rolloutEvents, repoFilter],
  );

  const healthyCount = filteredServices.filter((s) => s.status === 'healthy').length;
  const startingCount = filteredServices.filter((s) => s.status === 'starting').length;
  const degradedCount = filteredServices.filter((s) => s.status === 'degraded').length;
  const liveRolloutsCount = filteredRollouts.filter((r) => r.status === 'live').length;

  // Compute aggregate latency & uptime trend over time across monitored probes
  const trendSummary = useMemo(() => {
    const allSamples: ProbeSample[] = [];
    for (const s of filteredServices) {
      if (s.history) allSamples.push(...s.history);
    }
    if (allSamples.length === 0) {
      return { uptimePct: 100, p50: 0, p95: 0, series: [] as number[] };
    }
    const okCount = allSamples.filter((x) => x.status === 'healthy').length;
    const sortedLat = [...allSamples].map((x) => x.latency_ms).sort((a, b) => a - b);
    const p50 = sortedLat[Math.floor(sortedLat.length * 0.5)] ?? 0;
    const p95 = sortedLat[Math.min(sortedLat.length - 1, Math.floor(sortedLat.length * 0.95))] ?? 0;

    // Average latency across services at each tick index (up to 16 recent ticks)
    const maxLen = Math.min(
      16,
      Math.max(0, ...filteredServices.map((s) => s.history?.length ?? 0)),
    );
    const series: number[] = [];
    for (let i = 0; i < maxLen; i++) {
      let sum = 0;
      let cnt = 0;
      for (const s of filteredServices) {
        if (!s.history || s.history.length === 0) continue;
        const offset = s.history.length - maxLen + i;
        if (offset >= 0 && s.history[offset]) {
          sum += s.history[offset]!.latency_ms;
          cnt++;
        }
      }
      if (cnt > 0) series.push(Math.round(sum / cnt));
    }
    return {
      uptimePct: Math.round((okCount / allSamples.length) * 1000) / 10,
      p50,
      p95,
      series,
    };
  }, [filteredServices]);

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
      setNotice('Registered service health probe.');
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

  const handleCreateRollout = async (e: FormEvent) => {
    e.preventDefault();
    setBusyId('create-rollout');
    setError('');
    setNotice('');
    try {
      const created = await api.createRollout({
        repo_name: relRepo.trim(),
        version: relVersion.trim(),
        stage: relStage,
        commit_sha: relSHA.trim() || undefined,
        summary: relSummary.trim() || `Release ${relVersion.trim()}`,
      });
      setRolloutOpen(false);
      setRelSHA('');
      setRelSummary('');
      setNotice(`Started rollout ${created.version} (${created.repo_name}) in ${created.stage}.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create rollout');
    } finally {
      setBusyId(null);
    }
  };

  const handleAdvanceRollout = async (rel: Rollout) => {
    setBusyId('adv-' + rel.id);
    setError('');
    setNotice('');
    try {
      const updated = await api.advanceRollout(rel.id);
      setNotice(`Promoted ${updated.repo_name} ${updated.version} → ${updated.stage} (${updated.status}).`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to promote rollout');
    } finally {
      setBusyId(null);
    }
  };

  const handleRollback = async (rel: Rollout) => {
    setBusyId('rb-' + rel.id);
    setError('');
    setNotice('');
    try {
      const updated = await api.rollbackRollout(rel.id, 'Operator rollback from Services & Rollouts');
      setNotice(`Rolled back ${updated.repo_name} ${updated.version} in ${updated.stage}.`);
      onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Rollback failed');
    } finally {
      setBusyId(null);
    }
  };

  const filteredLogText = logFilter.trim()
    ? logs
        .split('\n')
        .filter((l) => l.toLowerCase().includes(logFilter.trim().toLowerCase()))
        .join('\n')
    : logs;

  return (
    <div className="space-y-6">
      <PageHeader
        eyebrow={activeClient ? `${activeClient} · Multi-Service Rollouts & Telemetry` : 'Deployments, Staging & Service Health Over Time'}
        title="Services & Rollouts"
        subtitle="Staged rollout progression (preview → staging → production), fleet latency & uptime trends over time, and Rootless Compose stacks."
        actions={
          <>
            <button
              type="button"
              disabled={probing}
              onClick={reprobeAll}
              className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] disabled:opacity-50 sm:min-h-0"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${probing ? 'animate-spin' : ''}`} />
              Re-probe
            </button>
            {!readOnly && (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setRelRepo(repoFilter || projects[0]?.name || 'matthewmc1/darkfactory');
                    setRolloutOpen(true);
                  }}
                  className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg border border-[#d4d1c7] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f3f2ec] sm:min-h-0"
                >
                  <ArrowUpRight className="h-3.5 w-3.5 text-[#d9481e]" />
                  Start Rollout
                </button>
                <button
                  type="button"
                  onClick={() => setAddOpen(true)}
                  className="inline-flex min-h-[38px] items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] sm:min-h-0"
                >
                  <Plus className="h-3.5 w-3.5" />
                  Register Service
                </button>
              </>
            )}
          </>
        }
      />

      {/* Project Filter Strip */}
      {allRepos.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => setRepoFilter('')}
            className={`rounded-md border px-2.5 py-1 text-[11px] font-medium ${
              repoFilter === ''
                ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#d4d1c7]'
            }`}
          >
            All Projects
          </button>
          {allRepos.map((rn) => (
            <button
              key={rn}
              type="button"
              onClick={() => setRepoFilter(rn === repoFilter ? '' : rn)}
              className={`font-mono-code rounded-md border px-2.5 py-1 text-[11px] font-medium ${
                repoFilter === rn
                  ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                  : 'border-[#e5e3dc] bg-white text-[#57554e] hover:border-[#d4d1c7]'
              }`}
            >
              {rn}
            </button>
          ))}
        </div>
      )}

      {/* Telemetry Summary & Latency Trend Over Time */}
      <div className="grid gap-3 lg:grid-cols-12">
        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4 lg:col-span-7">
          <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-3">
            <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Healthy</div>
            <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#0e6b44]">{healthyCount}</div>
            <div className="text-[10px] text-[#8a877f]">{trendSummary.uptimePct}% probe uptime</div>
          </div>
          <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-3">
            <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Starting</div>
            <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#9a4d09]">{startingCount}</div>
            <div className="text-[10px] text-[#8a877f]">warming stacks</div>
          </div>
          <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-3">
            <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Degraded</div>
            <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#b91c1c]">{degradedCount}</div>
            <div className="text-[10px] text-[#8a877f]">
              p50 {trendSummary.p50}ms · p95 {trendSummary.p95}ms
            </div>
          </div>
          <div className="rounded-xl border border-[#e5e3dc] bg-white px-3.5 py-3">
            <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">Live Releases</div>
            <div className="tabular-nums mt-0.5 text-lg font-semibold text-[#111110]">{liveRolloutsCount}</div>
            <div className="text-[10px] text-[#8a877f]">{filteredRollouts.length} tracked total</div>
          </div>
        </div>

        {/* Service Health Trend Over Time Chart */}
        <div className="flex flex-col justify-between rounded-xl border border-[#e5e3dc] bg-white px-4 py-3 lg:col-span-5">
          <div className="flex items-center justify-between text-[11px]">
            <span className="inline-flex items-center gap-1.5 font-semibold text-[#111110]">
              <Activity className="h-3.5 w-3.5 text-[#0e6b44]" />
              Fleet Latency Over Time
            </span>
            <span className="font-mono-code tabular-nums text-[#8a877f]">
              p50 {trendSummary.p50}ms · p95 {trendSummary.p95}ms
            </span>
          </div>
          <div className="mt-2">
            <FleetTrendChart series={trendSummary.series} degraded={degradedCount > 0} />
          </div>
        </div>
      </div>

      {notice && (
        <div className="rounded-lg border border-[#bbf7d0] bg-[#ecfdf5] px-3.5 py-2 text-xs text-[#0e6b44]">
          {notice}
        </div>
      )}
      {error && (
        <div className="rounded-lg border border-[#fecaca] bg-[#fef2f2] px-3.5 py-2.5 text-xs text-[#b91c1c]">
          {error}
        </div>
      )}

      {/* Rollout Progression Track */}
      <section aria-label="Rollout Pipeline" className="space-y-2.5">
        <div className="flex items-center justify-between">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-[#57554e]">
            Rollout Pipeline ({filteredRollouts.length})
          </h2>
        </div>

        <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
          {filteredRollouts.map((rel) => {
            const stages = ['preview', 'staging', 'production'];
            const currentIdx = Math.max(0, stages.indexOf(rel.stage));
            const canPromote =
              !readOnly &&
              rel.status !== 'rolled_back' &&
              !(rel.stage === 'production' && rel.status === 'live');
            const nextLabel =
              rel.stage === 'preview'
                ? 'Promote to Staging'
                : rel.stage === 'staging'
                  ? 'Promote to Production'
                  : 'Mark Live';

            return (
              <div key={rel.id} className="p-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono-code text-sm font-semibold text-[#111110]">
                        {rel.version}
                      </span>
                      <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                        {rel.repo_name}
                      </span>
                      <span className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold uppercase ${rolloutStatusClass(rel.status)}`}>
                        {rel.status.replace('_', ' ')}
                      </span>
                      {rel.commit_sha && (
                        <span className="font-mono-code inline-flex items-center gap-0.5 text-[11px] text-[#8a877f]">
                          <GitCommitHorizontal className="h-3 w-3" />
                          {rel.commit_sha}
                        </span>
                      )}
                    </div>
                    <p className="text-xs text-[#57554e]">{rel.summary}</p>
                    <div className="font-mono-code flex flex-wrap items-center gap-3 text-[10px] text-[#8a877f]">
                      {rel.health_snapshot?.healthy_services !== undefined && (
                        <span className="text-[#0e6b44]">
                          gate: {rel.health_snapshot.healthy_services} healthy · {rel.health_snapshot.avg_latency_ms ?? 0}ms avg
                        </span>
                      )}
                      {rel.linked_task_ids?.length > 0 && (
                        <span>tasks: {rel.linked_task_ids.join(', ')}</span>
                      )}
                    </div>
                  </div>

                  {/* Stage Stepper + Actions */}
                  <div className="flex flex-wrap items-center gap-3">
                    <div className="flex items-center gap-1" aria-label={`Stage ${rel.stage}`}>
                      {stages.map((st, idx) => {
                        const reached = idx <= currentIdx && rel.status !== 'rolled_back';
                        const isLiveProd = st === 'production' && rel.status === 'live';
                        return (
                          <div key={st} className="flex items-center gap-1">
                            <span
                              className={`rounded-md border px-2 py-0.5 text-[10px] font-medium capitalize ${
                                isLiveProd
                                  ? 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]'
                                  : reached
                                    ? 'border-[#111110] bg-[#111110] text-[#faf9f6]'
                                    : 'border-[#e5e3dc] bg-[#faf9f6] text-[#8a877f]'
                              }`}
                            >
                              {st}
                            </span>
                            {idx < stages.length - 1 && (
                              <span className="text-[10px] text-[#d4d1c7]">→</span>
                            )}
                          </div>
                        );
                      })}
                    </div>

                    {!readOnly && (
                      <div className="flex items-center gap-1.5">
                        {canPromote && (
                          <button
                            type="button"
                            disabled={busyId === 'adv-' + rel.id}
                            onClick={() => void handleAdvanceRollout(rel)}
                            className="inline-flex min-h-[36px] items-center gap-1 rounded-lg bg-[#111110] px-2.5 py-1 text-xs font-medium text-[#faf9f6] hover:bg-[#2a2a28] disabled:opacity-50 sm:min-h-0"
                          >
                            <CheckCircle2 className="h-3 w-3" />
                            {nextLabel}
                          </button>
                        )}
                        {rel.status !== 'rolled_back' && (
                          <button
                            type="button"
                            disabled={busyId === 'rb-' + rel.id}
                            onClick={() => void handleRollback(rel)}
                            title="Roll back release"
                            className="inline-flex min-h-[36px] items-center gap-1 rounded-lg border border-[#fecaca] bg-white px-2 py-1 text-xs font-medium text-[#b91c1c] hover:bg-[#fef2f2] disabled:opacity-50 sm:min-h-0"
                          >
                            <RotateCcw className="h-3 w-3" />
                            Rollback
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
          {filteredRollouts.length === 0 && (
            <div className="bg-paper-dots px-6 py-8 text-center text-xs text-[#8a877f]">
              No rollouts tracked yet for this filter. Click “Start Rollout” to track preview → staging → production progression over time.
            </div>
          )}
        </div>
      </section>

      {/* Connected Services & Live Probes */}
      <section aria-label="Connected Services" className="space-y-2.5">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-[#57554e]">
          Connected Services &amp; Live Probes ({filteredServices.length})
        </h2>
        <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
          {filteredServices.map((svc) => (
            <div key={svc.id} className="p-4 transition hover:bg-[#faf9f6]">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${statusDot(svc.status)}`} />
                    <h3 className="truncate text-sm font-semibold text-[#111110]">{svc.name}</h3>
                    <span className="font-mono-code rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] uppercase text-[#57554e]">
                      {svc.kind}
                    </span>
                    <span className={`rounded border px-1.5 py-0.5 text-[10px] font-medium ${statusBadge(svc.status)}`}>
                      {svc.status}
                    </span>
                    {svc.repo && (
                      <span className="font-mono-code text-[10px] text-[#8a877f]">{svc.repo}</span>
                    )}
                  </div>

                  <div className="font-mono-code mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[#8a877f]">
                    {svc.compose_project && <span>project: {svc.compose_project}</span>}
                    <span>containers: {svc.containers}</span>
                    {svc.http_code ? <span>HTTP {svc.http_code}</span> : null}
                    {svc.latency_ms ? <span className="tabular-nums text-[#111110]">{svc.latency_ms}ms</span> : null}
                  </div>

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

          {filteredServices.length === 0 && (
            <div className="bg-paper-dots px-6 py-10 text-center text-xs text-[#8a877f]">
              No services registered yet. Click “Register Service” or launch a worktree with Compose.
            </div>
          )}
        </div>
      </section>

      {/* Chronological Rollout Ledger Over Time */}
      {filteredEvents.length > 0 && (
        <section aria-label="Rollout History Over Time" className="space-y-2.5">
          <div className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wider text-[#57554e]">
            <Clock className="h-3.5 w-3.5" />
            Rollout &amp; Delivery Ledger Over Time ({filteredEvents.length})
          </div>
          <div className="divide-y divide-[#e5e3dc] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
            {filteredEvents.slice(0, 12).map((ev) => (
              <div key={ev.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs">
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                  <span className={`rounded border px-1.5 py-0.5 text-[10px] font-semibold uppercase ${rolloutStatusClass(ev.event_type)}`}>
                    {ev.event_type}
                  </span>
                  <span className="font-mono-code text-[11px] font-medium text-[#111110]">
                    {ev.repo_name} · {ev.stage}
                  </span>
                  <span className="text-[#57554e]">{ev.note}</span>
                </div>
                <div className="font-mono-code flex items-center gap-3 text-[10px] text-[#8a877f]">
                  {ev.metrics?.avg_latency_ms !== undefined && (
                    <span>{ev.metrics.avg_latency_ms}ms avg</span>
                  )}
                  <span>{formatShortTime(ev.created_at)}</span>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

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

      {/* Start Rollout Modal */}
      {rolloutOpen && (
        <div
          className="fixed inset-0 z-50 flex items-end justify-center bg-[#111110]/25 p-0 backdrop-blur-[2px] sm:items-center sm:p-4"
          onClick={() => setRolloutOpen(false)}
        >
          <div
            className="max-h-[90vh] w-full max-w-md overflow-y-auto rounded-t-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_24px_60px_rgba(17,17,16,0.16)] sm:rounded-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="mb-4 flex items-center justify-between border-b border-[#e5e3dc] pb-3">
              <h2 className="text-[15px] font-semibold text-[#111110]">Start Staged Rollout</h2>
              <button type="button" onClick={() => setRolloutOpen(false)} className="text-[#8a877f] hover:text-[#111110]">
                <X className="h-4 w-4" />
              </button>
            </div>
            <form onSubmit={handleCreateRollout} className="space-y-3">
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Project / Repo</label>
                <input
                  required
                  value={relRepo}
                  onChange={(e) => setRelRepo(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Version / Release</label>
                  <input
                    required
                    placeholder="v0.5.0"
                    value={relVersion}
                    onChange={(e) => setRelVersion(e.target.value)}
                    className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Initial Stage</label>
                  <select
                    value={relStage}
                    onChange={(e) => setRelStage(e.target.value as 'preview' | 'staging' | 'production')}
                    className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                  >
                    <option value="preview">Preview</option>
                    <option value="staging">Staging</option>
                    <option value="production">Production</option>
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Commit SHA (optional)</label>
                <input
                  placeholder="e.g. 3fe1577"
                  value={relSHA}
                  onChange={(e) => setRelSHA(e.target.value)}
                  className="font-mono-code w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-[#57554e]">Release Summary</label>
                <textarea
                  rows={2}
                  placeholder="Key capabilities, architecture changes, and rollout gates..."
                  value={relSummary}
                  onChange={(e) => setRelSummary(e.target.value)}
                  className="w-full rounded-lg border border-[#d4d1c7] bg-[#faf9f6] px-3 py-2 text-xs text-[#111110]"
                />
              </div>
              <div className="flex justify-end gap-2 border-t border-[#e5e3dc] pt-3">
                <button
                  type="button"
                  onClick={() => setRolloutOpen(false)}
                  className="rounded-lg border border-[#d4d1c7] px-3.5 py-2 text-xs text-[#57554e]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busyId === 'create-rollout'}
                  className="rounded-lg bg-[#111110] px-4 py-2 text-xs font-medium text-[#faf9f6]"
                >
                  Start Rollout
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Register Custom Service Modal */}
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
                  <label className="mb-1 block text-xs font-medium text-[#57554e]">Project / Repo</label>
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
                  Save &amp; Probe
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}

function FleetTrendChart({ series, degraded }: { series: number[]; degraded: boolean }) {
  if (series.length < 2) {
    return (
      <div className="flex h-10 items-center text-[11px] text-[#8a877f]">
        Collecting probe samples over time...
      </div>
    );
  }
  const width = 320;
  const height = 42;
  const max = Math.max(15, ...series);
  const step = width / (series.length - 1);
  const pts = series.map((v, i) => {
    const x = i * step;
    const y = height - 4 - (Math.min(v, max) / max) * (height - 8);
    return `${x.toFixed(1)},${y.toFixed(1)}`;
  });
  const area = `0,${height} ${pts.join(' ')} ${width},${height}`;
  const stroke = degraded ? '#d9481e' : '#0e6b44';
  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      className="h-11 w-full overflow-visible"
      aria-label="Fleet latency over time"
    >
      <polygon points={area} fill={degraded ? 'rgba(217,72,30,0.08)' : 'rgba(14,107,68,0.08)'} />
      <polyline
        fill="none"
        stroke={stroke}
        strokeWidth="1.75"
        strokeLinecap="round"
        strokeLinejoin="round"
        points={pts.join(' ')}
      />
    </svg>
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

function formatShortTime(ts: string): string {
  try {
    const d = new Date(ts);
    return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  } catch {
    return ts;
  }
}

function rolloutStatusClass(status: string): string {
  switch (status) {
    case 'live':
    case 'verified':
      return 'border-[#bbf7d0] bg-[#ecfdf5] text-[#0e6b44]';
    case 'rolled_back':
    case 'degraded':
      return 'border-[#fecaca] bg-[#fef2f2] text-[#b91c1c]';
    case 'promoted':
    case 'verifying':
      return 'border-[#fde68a] bg-[#fffbeb] text-[#9a4d09]';
    default:
      return 'border-[#e5e3dc] bg-[#f3f2ec] text-[#57554e]';
  }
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
