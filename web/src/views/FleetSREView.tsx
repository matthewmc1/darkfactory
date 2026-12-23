import {
  Activity,
  AlertTriangle,
  Cpu,
  ExternalLink,
  GitPullRequest,
  Lock,
  Plus,
  Terminal,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { AutomationSessionList } from '../components/AutomationSessionList';
import type { FactoryStatusResponse, Run, ScopeLock, ServiceStatus } from '../types';

interface Props {
  factory: FactoryStatusResponse | null;
  runs: Run[];
  locks: ScopeLock[];
  services: ServiceStatus[];
  readOnly: boolean;
  onSelectRun: (runId: string) => void;
  onNewRun: () => void;
  onRefresh: () => void;
}

export function FleetSREView({
  factory,
  runs,
  locks,
  services,
  readOnly,
  onSelectRun,
  onNewRun,
  onRefresh,
}: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const workers = factory?.workers ?? [];
  const jobs = factory?.jobs ?? [];
  const prHistory = factory?.pr_reviews ?? [];
  const incidents = factory?.incidents ?? [];
  const activeRuns = runs.filter((r) => !r.id.startsWith('run_pr_'));

  const runAction = async (key: string, fn: () => Promise<string>) => {
    setBusy(key);
    setNotice(null);
    try {
      const msg = await fn();
      setNotice(msg);
      onRefresh();
    } catch (e) {
      setNotice(`Error: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="mx-auto max-w-5xl space-y-6 pb-16">
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Execution Workers, Live Sessions & SRE Telemetry
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-[#111110]">Live Fleet & SRE</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Inspect connected workers, attach to live isolated PTY runs, audit recent PR decisions, and monitor GCP SRE incidents.
          </p>
        </div>
        {!readOnly && (
          <button
            type="button"
            onClick={onNewRun}
            className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#2a2a28]"
          >
            <Plus className="h-3.5 w-3.5 text-[#d9481e]" />
            Launch Session
          </button>
        )}
      </div>

      {notice && (
        <div className="flex items-center justify-between rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110]">
          <span>{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* Workers & Live PTY Sessions */}
      <div className="grid gap-5 lg:grid-cols-12">
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5 lg:col-span-5">
          <div className="flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Cpu className="h-4 w-4" />
              Connected Workers ({workers.length})
            </h2>
          </div>
          <div className="mt-3 space-y-2">
            {workers.length === 0 ? (
              <p className="text-xs text-[#57554e]">No worker nodes registered yet. Run <code className="rounded bg-[#f4f3ee] px-1">df worker</code>.</p>
            ) : (
              workers.map((w) => (
                <div key={w.id} className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] p-3 text-xs">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold text-[#111110]">{w.hostname}</span>
                    <span className="rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                      {w.status} · {w.active_slots}/{w.max_slots} slots
                    </span>
                  </div>
                  <div className="mt-1 text-[11px] text-[#57554e]">
                    {w.os}/{w.arch} · {w.capabilities.join(', ')}
                  </div>
                </div>
              ))
            )}
          </div>

          {jobs.length > 0 && (
            <div className="mt-4">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">Worker Queue ({jobs.length})</div>
              <div className="mt-1.5 space-y-1.5">
                {jobs.slice(0, 6).map((j) => (
                  <div key={j.id} className="flex items-center justify-between rounded border border-[#e5e3dc] px-2.5 py-1.5 text-xs">
                    <span className="truncate font-medium text-[#111110]">
                      {j.github_issue_number ? `#${j.github_issue_number} ` : ''}{j.title}
                    </span>
                    <span className="ml-2 shrink-0 rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                      {j.status}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </section>

        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5 lg:col-span-7">
          <div className="flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Terminal className="h-4 w-4" />
              Live Agent Sessions ({activeRuns.length})
            </h2>
            {locks.length > 0 && (
              <span className="inline-flex items-center gap-1 rounded-full bg-[#f4f3ee] px-2 py-0.5 text-[10px] font-medium text-[#57554e]">
                <Lock className="h-3 w-3" /> {locks.length} scope lock(s)
              </span>
            )}
          </div>
          {activeRuns.length === 0 ? (
            <p className="mt-4 rounded-lg border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
              No interactive PTY runs active. Autonomous jobs spawn isolated worktrees automatically when <code className="rounded bg-white px-1">ai-ready</code> tickets arrive, or click <strong>Launch Session</strong> for a manual run.
            </p>
          ) : (
            <div className="mt-3 divide-y divide-[#efede7]">
              {activeRuns.map((r) => (
                <button
                  key={r.id}
                  type="button"
                  onClick={() => onSelectRun(r.id)}
                  className="flex w-full items-center justify-between gap-3 py-2.5 text-left transition hover:bg-[#faf9f6]"
                >
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-sm font-medium text-[#111110]">{r.title}</div>
                    <div className="font-mono-code text-[11px] text-[#8a877f]">
                      {r.repo} · {r.branch} · {r.active_runner} ({r.backend})
                    </div>
                  </div>
                  <span className="shrink-0 rounded-full bg-[#f4f3ee] px-2 py-0.5 text-[10px] font-semibold text-[#57554e]">
                    {r.state}
                  </span>
                </button>
              ))}
            </div>
          )}
        </section>
      </div>

      {/* Unified Automation Context Sessions & Delivery Trail (Mobile + Desktop) */}
      <AutomationSessionList
        sessions={factory?.automation_sessions ?? []}
        readOnly={readOnly}
        onRefresh={onRefresh}
        onNotice={setNotice}
      />

      {/* Real GitHub PR Ledger */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
          <GitPullRequest className="h-4 w-4" />
          GitHub Pull Request Activity ({prHistory.length})
        </h2>
        {prHistory.length === 0 ? (
          <p className="mt-3 text-xs text-[#57554e]">No GitHub PRs evaluated yet.</p>
        ) : (
          <div className="mt-3 divide-y divide-[#efede7]">
            {prHistory.map((pr) => (
              <div key={pr.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="font-mono-code text-[#8a877f]">{pr.repo_name}#{pr.pr_number}</span>
                    <span className="truncate font-medium text-[#111110]">{pr.title}</span>
                    {pr.pr_url && (
                      <a href={pr.pr_url} target="_blank" rel="noreferrer" className="text-[#8a877f] hover:text-[#111110]">
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    )}
                  </div>
                  <div className="text-[11px] text-[#57554e]">
                    {pr.builder_runner} → {pr.reviewer_runner} · static {pr.static_risk_floor} · effective {pr.effective_risk} · CI {pr.ci_status}
                  </div>
                </div>
                <span className="rounded-full bg-[#f4f3ee] px-2.5 py-0.5 text-[10px] font-semibold text-[#57554e]">
                  {pr.state.replace(/_/g, ' ')}
                </span>
              </div>
            ))}
          </div>
        )}
      </section>

      {/* SRE Observability, Live App Health & Incident Log */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Activity className="h-4 w-4 text-[#d9481e]" />
              SRE Observability & Incident Log
            </h2>
            <p className="mt-0.5 text-[11px] text-[#57554e]">
              GCP Cloud Monitoring / OTel alerts arrive at <code className="rounded bg-[#f4f3ee] px-1">POST /api/v1/sre/webhooks/gcp</code>
            </p>
          </div>
          {!readOnly && (
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                runAction('sim-sre', async () => {
                  const svc = factory?.objectives[0]?.observability.gcp_service || 'web';
                  const r = await api.simulateGCPIncident(svc, `Cloud Run 5xx Spike (${svc})`, 'P1');
                  return `Ingested & triaged simulated ${r.incident.severity} alert (${r.incident.id}).`;
                })
              }
              className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
            >
              Simulate GCP Alert
            </button>
          )}
        </div>

        {services.length > 0 && (
          <div className="mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            {services.map((s) => (
              <div key={s.id} className="flex items-center justify-between rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2 text-xs">
                <div className="min-w-0">
                  <div className="truncate font-medium text-[#111110]">{s.name}</div>
                  <div className="truncate font-mono-code text-[10px] text-[#8a877f]">{s.health_url || s.compose_project}</div>
                </div>
                <span
                  className={`ml-2 shrink-0 rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                    s.status === 'healthy'
                      ? 'bg-[#e7f4ee] text-[#0e6b44]'
                      : s.status === 'degraded'
                        ? 'bg-[#fef4e5] text-[#9a5504]'
                        : 'bg-[#f4f3ee] text-[#57554e]'
                  }`}
                >
                  {s.status}
                </span>
              </div>
            ))}
          </div>
        )}

        <div className="mt-4 divide-y divide-[#efede7]">
          {incidents.length === 0 ? (
            <p className="py-2 text-xs text-[#57554e]">No SRE incidents recorded.</p>
          ) : (
            incidents.map((inc) => (
              <div key={inc.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <AlertTriangle className="h-3.5 w-3.5 text-[#d9481e]" />
                    <span className="font-semibold text-[#111110]">[{inc.severity}] {inc.title}</span>
                    <span className="font-mono-code text-[11px] text-[#8a877f]">{inc.service_name}</span>
                  </div>
                  {inc.triage_notes && <div className="mt-0.5 text-[11px] text-[#57554e]">{inc.triage_notes}</div>}
                </div>
                <span className="rounded-full bg-[#f4f3ee] px-2 py-0.5 text-[10px] font-semibold text-[#57554e]">
                  {inc.status}
                </span>
              </div>
            ))
          )}
        </div>
      </section>
    </div>
  );
}
