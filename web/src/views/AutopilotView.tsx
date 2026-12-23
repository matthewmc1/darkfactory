import {
  Activity,
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Cpu,
  ExternalLink,
  GitPullRequest,
  Plus,
  Sparkles,
  Terminal,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { ActiveBuildCard } from '../components/ActiveBuildInspector';
import { AutomationSessionList } from '../components/AutomationSessionList';
import { dedupeAutomationSessions, inferPRApp, isRealRun, productDisplayName } from '../lib/format';
import type { FactoryProject, FactoryStatusResponse, PlannedTicketProposal, Run, ServiceStatus } from '../types';

interface Props {
  factory: FactoryStatusResponse | null;
  projects: FactoryProject[];
  runs: Run[];
  services: ServiceStatus[];
  readOnly: boolean;
  onSelectRun: (runId: string) => void;
  onNewRun: () => void;
  onRefresh: () => void;
}

export function AutopilotView({
  factory,
  projects,
  runs,
  services,
  readOnly,
  onSelectRun,
  onNewRun,
  onRefresh,
}: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);
  const [showHealth, setShowHealth] = useState(false);

  const realProjects = projects.filter((p) => !p.name.startsWith('org/'));
  const objectives = factory?.objectives ?? [];
  const workers = factory?.workers ?? [];
  const jobs = factory?.jobs ?? [];
  const activeJobs = jobs.filter((j) => j.status === 'queued' || j.status === 'leased' || j.status === 'running');
  const realRuns = runs.filter(isRealRun);
  const activeRuns = realRuns.filter(
    (r) => r.state === 'working' || r.state === 'starting' || r.state === 'blocked_approval' || r.state === 'failing_over',
  );
  const pastRuns = realRuns.filter((r) => !activeRuns.some((a) => a.id === r.id));
  const [showPastRuns, setShowPastRuns] = useState(false);
  const sessions = dedupeAutomationSessions(factory?.automation_sessions ?? []);
  const shippedPRs = (factory?.pr_reviews ?? []).filter(
    (p) => p.state === 'auto_merged' || p.state === 'approved_merged',
  );
  const openIncidents = (factory?.incidents ?? []).filter((i) => i.status !== 'resolved');
  const healthyServices = services.filter((s) => s.status === 'healthy' || s.status === 'degraded');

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
      {/* Product-Builder Autopilot Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Self-Planning, Active Builds &amp; Shipped Outcomes
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-[-0.02em] text-[#111110]">Autopilot</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Watch what your autonomous engineering fleet is planning, building, and delivering across your products.
          </p>
        </div>

        {!readOnly && (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                void runAction('plan', async () => {
                  const r = await api.runObjectivePlanner(realProjects[0]?.name || '', false);
                  setProposals(r.proposals);
                  return `Drafted ${r.proposals.length} goal-aligned build proposal(s).`;
                })
              }
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#111110] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
            >
              <Sparkles className="h-3.5 w-3.5 text-[#d9481e]" />
              {busy === 'plan' ? 'Planning…' : 'Draft Next Cycle Plan'}
            </button>
            <button
              type="button"
              onClick={onNewRun}
              className="inline-flex items-center gap-1.5 rounded-xl border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:border-[#111110]"
            >
              <Plus className="h-3.5 w-3.5" />
              Manual Session
            </button>
          </div>
        )}
      </div>

      {notice && (
        <div className="flex items-center justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110]">
          <span>{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* 4-Stage Autonomous Pipeline Summary */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        {[
          { label: 'Backlog Proposals', value: factory?.funnel.needs_human_issues ?? 0, sub: 'awaiting build approval' },
          { label: 'Queued for Build', value: (factory?.funnel.ai_ready_issues ?? 0) + (factory?.funnel.queued_jobs ?? 0), sub: 'ready for pickup' },
          { label: 'Building Now', value: activeJobs.filter((j) => j.status !== 'queued').length + realRuns.filter((r) => r.state === 'working' || r.state === 'starting').length, sub: `${workers.length} worker node online` },
          { label: 'Auto-Shipped Today', value: factory?.funnel.auto_merged_today ?? 0, sub: `${factory?.funnel.auto_merged_total ?? 0} total auto-merged` },
        ].map((item) => (
          <div key={item.label} className="rounded-2xl border border-[#e5e3dc] bg-white p-4">
            <div className="text-[11px] font-medium text-[#8a877f]">{item.label}</div>
            <div className="mt-1 text-2xl font-semibold tabular-nums text-[#111110]">{item.value}</div>
            <div className="mt-0.5 text-[11px] text-[#57554e]">{item.sub}</div>
          </div>
        ))}
      </div>

      {/* Self-Planned Proposals Drawer */}
      {proposals.length > 0 && (
        <section className="rounded-2xl border border-[#d4d1c7] bg-white p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Sparkles className="h-4 w-4 text-[#d9481e]" />
              Proposed Next-Cycle Builds ({proposals.length})
            </h2>
            {!readOnly && realProjects[0] && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction('create-prop', async () => {
                    const r = await api.runObjectivePlanner(realProjects[0]!.name, true);
                    setProposals(r.proposals);
                    return `Opened ${r.proposals.filter((x) => x.created).length} backlog ticket(s).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#111110] px-3 py-1.5 text-xs font-medium text-white"
              >
                Create Backlog Tickets
                <ArrowRight className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
          <div className="mt-3 divide-y divide-[#efede7]">
            {proposals.map((p, idx) => (
              <div key={idx} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div>
                  <span className="mr-1.5 rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                    {productDisplayName(p.app_name, objectives, p.repo_name)}
                  </span>
                  <span className="font-medium text-[#111110]">{p.title}</span>
                  <div className="mt-0.5 text-[11px] text-[#57554e]">{p.expected_impact}</div>
                </div>
                <span className="rounded-full bg-[#fef4e5] px-2.5 py-0.5 text-[10px] font-semibold text-[#9a5504]">
                  {p.created ? `Created #${p.github_number}` : `${p.predicted_risk} risk`}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Active Builds & Interactive Agent Runs (Full Live X-Ray Inspector!) */}
      <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Terminal className="h-4 w-4 text-[#111110]" />
              Active Builds &amp; Queue ({activeJobs.length + activeRuns.length})
            </h2>
            <p className="mt-0.5 text-[11px] text-[#57554e]">
              Click any build for live X-ray visibility: pipeline stage, files being edited in the worktree, live diff, and streaming output.
            </p>
          </div>
          {workers.length > 0 && (
            <span className="inline-flex items-center gap-1.5 rounded-full bg-[#e7f4ee] px-2.5 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
              <Cpu className="h-3 w-3" />
              {workers[0]!.hostname.replace(/\.local$/i, '')} · {workers[0]!.active_slots}/{workers[0]!.max_slots} slots
            </span>
          )}
        </div>

        {activeJobs.length === 0 && activeRuns.length === 0 ? (
          <p className="mt-3 rounded-xl border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
            The fleet is caught up. Approve any item in <strong>Review → Backlog &amp; Jira</strong> or click <strong>Build Now</strong> on a Product Challenge to kick off an autonomous build.
          </p>
        ) : (
          <div className="mt-3 space-y-2.5">
            {activeJobs.map((j) => (
              <ActiveBuildCard
                key={j.id}
                job={j}
                objectives={objectives}
                readOnly={readOnly}
                onRefresh={onRefresh}
                onNotice={setNotice}
              />
            ))}
            {activeRuns.map((r) => (
              <button
                key={r.id}
                type="button"
                onClick={() => onSelectRun(r.id)}
                className="flex w-full items-center justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 px-3.5 py-3 text-left transition hover:border-[#111110] hover:bg-white"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="inline-flex items-center gap-1 rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                      <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-[#0e6b44]" />
                      {r.state}
                    </span>
                    <span className="font-mono-code text-[10px] text-[#8a877f]">{r.active_runner}</span>
                  </div>
                  <div className="mt-1 truncate text-xs font-semibold text-[#111110]">{r.title}</div>
                  <div className="text-[11px] text-[#8a877f]">{r.repo} · {r.branch}</div>
                </div>
                <span className="shrink-0 whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[10px] font-medium text-[#111110]">
                  Attach Terminal →
                </span>
              </button>
            ))}
          </div>
        )}

        {pastRuns.length > 0 && (
          <div className="mt-3 border-t border-[#efede7] pt-3">
            <button
              type="button"
              onClick={() => setShowPastRuns((v) => !v)}
              className="flex w-full items-center justify-between text-left text-[11px] font-medium text-[#57554e] hover:text-[#111110]"
            >
              <span>Completed &amp; Past Interactive Sessions ({pastRuns.length})</span>
              {showPastRuns ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
            </button>
            {showPastRuns && (
              <div className="mt-2 divide-y divide-[#efede7]">
                {pastRuns.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => onSelectRun(r.id)}
                    className="flex w-full items-center justify-between gap-2 py-2 text-left text-xs hover:bg-[#faf9f6]"
                  >
                    <span className="truncate font-medium text-[#111110]">{r.title}</span>
                    <span className="shrink-0 rounded-full bg-[#f4f3ee] px-2 py-0.5 text-[10px] font-medium text-[#57554e]">
                      {r.state}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </section>

      {/* Unified Deduplicated Automation Context Sessions & Delivery Log */}
      <AutomationSessionList
        sessions={sessions}
        title="Automation Activity & Delivery Trail"
        subtitle="Every self-plan, pillar audit, autonomous build, and Orca thread logs its context and outcomes here."
        readOnly={readOnly}
        onRefresh={onRefresh}
        onNotice={setNotice}
      />

      {/* Shipped Outcomes Feed */}
      {shippedPRs.length > 0 && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <GitPullRequest className="h-4 w-4 text-[#0e6b44]" />
            Recently Shipped ({shippedPRs.length})
          </h2>
          <div className="mt-3 divide-y divide-[#efede7]">
            {shippedPRs.slice(0, 8).map((pr) => (
              <div key={pr.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div className="flex min-w-0 flex-1 items-center gap-2">
                  <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[#0e6b44]" />
                  <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                    {productDisplayName(inferPRApp(pr), objectives, pr.repo_name)}
                  </span>
                  <span className="truncate font-medium text-[#111110]">{pr.title}</span>
                  {pr.pr_url && (
                    <a href={pr.pr_url} target="_blank" rel="noreferrer" className="shrink-0 text-[#8a877f] hover:text-[#111110]">
                      <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                </div>
                <span className="shrink-0 whitespace-nowrap rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                  shipped
                </span>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Quiet Production Health Disclosure (only loud if an incident is actually open!) */}
      <section className={`rounded-2xl border p-4 ${openIncidents.length > 0 ? 'border-[#f6c5c2] bg-[#fdeceb]/40' : 'border-[#e5e3dc] bg-white'}`}>
        <button
          type="button"
          onClick={() => setShowHealth((v) => !v)}
          className="flex w-full items-center justify-between gap-3 text-left"
        >
          <div className="flex items-center gap-2">
            {openIncidents.length > 0 ? (
              <AlertTriangle className="h-4 w-4 text-[#b42318]" />
            ) : (
              <Activity className="h-4 w-4 text-[#0e6b44]" />
            )}
            <div>
              <div className="text-xs font-semibold text-[#111110]">
                Production Health · {openIncidents.length > 0 ? `${openIncidents.length} active alert(s)` : 'All monitored systems calm'}
              </div>
              <div className="text-[11px] text-[#57554e]">
                {workers.length} active worker node{workers.length === 1 ? '' : 's'} · {healthyServices.length} live health probe{healthyServices.length === 1 ? '' : 's'}
              </div>
            </div>
          </div>
          {showHealth ? <ChevronUp className="h-4 w-4 text-[#8a877f]" /> : <ChevronDown className="h-4 w-4 text-[#8a877f]" />}
        </button>

        {(showHealth || openIncidents.length > 0) && (
          <div className="mt-3 space-y-3 border-t border-[#e5e3dc] pt-3">
            {openIncidents.map((inc) => (
              <div key={inc.id} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[#f6c5c2] bg-white p-3 text-xs">
                <div>
                  <span className="mr-1.5 rounded bg-[#b42318] px-1.5 py-0.5 text-[10px] font-bold text-white">{inc.severity}</span>
                  <span className="font-semibold text-[#111110]">{inc.title}</span>
                  {inc.triage_notes && <p className="mt-0.5 text-[11px] text-[#57554e]">{inc.triage_notes}</p>}
                </div>
                {!readOnly && (
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      void runAction(`res-ap-${inc.id}`, async () => {
                        await api.resolveSREIncident(inc.id);
                        return `Resolved alert ${inc.id}.`;
                      })
                    }
                    className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#57554e]"
                  >
                    Resolve
                  </button>
                )}
              </div>
            ))}
            {healthyServices.length > 0 && (
              <div className="grid gap-2 sm:grid-cols-3">
                {healthyServices.map((s) => (
                  <div key={s.id} className="flex items-center justify-between rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-3 py-2 text-xs">
                    <span className="truncate font-medium text-[#111110]">{s.name}</span>
                    <span className="ml-2 shrink-0 rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                      {s.status}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </section>
    </div>
  );
}
