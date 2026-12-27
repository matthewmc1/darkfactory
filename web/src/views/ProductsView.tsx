import {
  AlertCircle,
  ArrowRight,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Layers,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Zap,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { ActiveBuildCard } from '../components/ActiveBuildInspector';
import {
  PILLAR_LABELS,
  formatMetricValue,
  humanizeMetric,
  inferIssueApp,
  inferPRApp,
  isRealRun,
  productDisplayName,
  productInitials,
  progressPercent,
  scoreBadgeTone,
  scoreBarTone,
  scoreTextTone,
} from '../lib/format';
import type {
  AppObjective,
  AuditFinding,
  FactoryProject,
  FactoryStatusResponse,
  OrcaRuntimeStatus,
  PlannedTicketProposal,
  Run,
  WorkstreamAudit,
} from '../types';

interface Props {
  projects: FactoryProject[];
  factory: FactoryStatusResponse | null;
  orca?: OrcaRuntimeStatus | null;
  runs: Run[];
  readOnly: boolean;
  onRefresh: () => void;
  onSelectProduct: (objectiveId: string, pillar?: string) => void;
  onOpenReview: () => void;
  onNewProject: () => void;
}

interface FleetChallengeItem {
  repoName: string;
  appName: string;
  productName: string;
  finding: AuditFinding;
}

const ACCENT_AVATARS = [
  'bg-[#111110] text-[#faf9f6]',
  'bg-[#0e6b44] text-white',
  'bg-[#d9481e] text-white',
  'bg-[#1d4ed8] text-white',
  'bg-[#7c2d12] text-white',
];

export function ProductsView({
  projects,
  factory,
  orca,
  runs,
  readOnly,
  onRefresh,
  onSelectProduct,
  onOpenReview,
  onNewProject,
}: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);
  const [challengePillar, setChallengePillar] = useState<string>('');

  const realProjects = projects.filter((p) => !p.name.startsWith('org/'));
  const objectives = factory?.objectives ?? [];
  const audits = factory?.audits ?? [];
  const openPRs = (factory?.pr_reviews ?? []).filter(
    (p) => p.state === 'escalated_human' || p.state === 'pending_review',
  );
  const needsHuman = factory?.needs_human_issues ?? [];
  const aiReady = factory?.ai_ready_issues ?? [];
  const activeJobs = (factory?.jobs ?? []).filter((j) => j.status === 'queued' || j.status === 'leased' || j.status === 'running');
  const activeRealRuns = runs.filter((r) => isRealRun(r) && (r.state === 'working' || r.state === 'starting'));
  const orcaWorkspaces = orca?.workspaces ?? [];
  const orcaRepos = orca?.repos ?? [];

  const runAction = async (key: string, fn: () => Promise<string>) => {
    setBusy(key);
    setNotice(null);
    setMenuOpen(false);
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

  const findAudit = (repoName: string, appName = ''): WorkstreamAudit | undefined =>
    audits.find((a) => a.repo_name === repoName && (a.app_name || '') === appName);

  const isOrcaActive = (repoName: string, appName: string) => {
    const proj = realProjects.find((p) => p.name === repoName);
    const orcaRepo = orcaRepos.find((r) => proj?.local_path && r.path === proj.local_path);
    const low = appName.toLowerCase();
    return orcaWorkspaces.some((w) => {
      if (w.is_main_worktree || w.is_archived) return false;
      if (orcaRepo && w.repo_id !== orcaRepo.id) return false;
      return (
        w.display_name.toLowerCase().includes(`apps/${low}`) ||
        w.path.toLowerCase().endsWith(`/app-${low}`) ||
        (w.branch ?? '').toLowerCase().endsWith(`app-${low}`)
      );
    });
  };

  // Deduplicated, highest-leverage cross-portfolio recommendations (keep needs_human GH issues visible so users can click Pick Up Now).
  const fleetChallenges: FleetChallengeItem[] = [];
  const seenGlobalTitles = new Set<string>();
  const sevRank: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 };
  for (const a of audits) {
    for (const f of a.findings ?? []) {
      if (f.workflow_state === 'delivered' || f.workflow_state === 'building' || f.workflow_state === 'ai_ready') continue;
      if (f.pillar === 'cost_billing' && seenGlobalTitles.has(f.title)) continue;
      if (f.pillar === 'cost_billing') seenGlobalTitles.add(f.title);
      fleetChallenges.push({
        repoName: a.repo_name,
        appName: a.app_name || '',
        productName: a.app_name
          ? productDisplayName(a.app_name, objectives, a.repo_name)
          : `${a.repo_name.split('/')[1] || a.repo_name} (Platform)`,
        finding: f,
      });
    }
  }
  fleetChallenges.sort((a, b) => (sevRank[a.finding.severity] ?? 9) - (sevRank[b.finding.severity] ?? 9));

  const buildingNowCount = activeJobs.length + activeRealRuns.length;
  const openReviewCount = openPRs.length + (factory?.incidents ?? []).filter((i) => i.status !== 'resolved').length;

  const renderProductCard = (obj: AppObjective, index: number) => {
    const audit = findAudit(obj.repo_name, obj.app_name);
    const pct = progressPercent(obj.north_star_current, obj.north_star_target);
    const appPRs = openPRs.filter((pr) => pr.repo_name === obj.repo_name && inferPRApp(pr) === obj.app_name);
    const appBacklog = needsHuman.filter((iss) => iss.repo_name === obj.repo_name && inferIssueApp(iss) === obj.app_name);
    const appQueued =
      aiReady.filter((iss) => iss.repo_name === obj.repo_name && inferIssueApp(iss) === obj.app_name).length +
      activeJobs.filter((j) => j.repo_name === obj.repo_name && j.app_name === obj.app_name).length;

    const openFindings = (audit?.findings ?? []).filter((f) => !f.ticket_created);
    const topChallenge =
      openFindings.find((f) => f.pillar !== 'cost_billing') ?? openFindings[0];
    const orcaLinked = isOrcaActive(obj.repo_name, obj.app_name);

    const statusBadge =
      appQueued > 0
        ? { label: `Building (${appQueued})`, cls: 'bg-[#e7f4ee] text-[#0e6b44]' }
        : appPRs.length > 0
          ? { label: `${appPRs.length} Ready to Review`, cls: 'bg-[#fef4e5] text-[#9a5504]' }
          : (audit?.overall_score ?? 80) < 70
            ? { label: 'Needs Attention', cls: 'bg-[#fdeceb] text-[#b42318]' }
            : { label: 'On Track', cls: 'bg-[#f4f3ee] text-[#57554e]' };

    const avatarCls = ACCENT_AVATARS[index % ACCENT_AVATARS.length]!;
    const repoShort = obj.repo_name.split('/')[1] || obj.repo_name;

    return (
      <article
        key={obj.id}
        className="group flex min-w-0 flex-col justify-between rounded-2xl border border-[#e5e3dc] bg-white p-5 transition duration-150 hover:border-[#cfcbb8] hover:shadow-[0_6px_24px_rgba(17,17,16,0.05)]"
      >
        <div className="min-w-0">
          {/* Clean Product Identity Row */}
          <div className="flex items-start justify-between gap-3">
            <button
              type="button"
              onClick={() => onSelectProduct(obj.id)}
              className="flex min-w-0 flex-1 items-center gap-3 text-left"
            >
              <span
                className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-xs font-semibold tracking-tight ${avatarCls}`}
              >
                {productInitials(obj.display_name)}
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <h3 className="truncate text-[16px] font-semibold tracking-[-0.015em] text-[#111110] group-hover:underline">
                    {obj.display_name}
                  </h3>
                  <span className={`whitespace-nowrap rounded-full px-2 py-0.5 text-[10px] font-semibold ${statusBadge.cls}`}>
                    {statusBadge.label}
                  </span>
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-[#8a877f]">
                  <span>{repoShort}</span>
                  {orcaLinked && (
                    <>
                      <span>·</span>
                      <span className="text-[#0e6b44]">Orca synced</span>
                    </>
                  )}
                </div>
              </div>
            </button>

            {audit && (
              <button
                type="button"
                onClick={() => onSelectProduct(obj.id)}
                title="Overall product health score across Performance, Security, Cost, and Goals"
                className={`shrink-0 whitespace-nowrap rounded-xl border px-2.5 py-1 text-right transition ${scoreBadgeTone(audit.overall_score)}`}
              >
                <div className="text-[9px] font-semibold uppercase tracking-wider opacity-80">Health</div>
                <div className="text-base leading-tight font-semibold tabular-nums">{audit.overall_score}</div>
              </button>
            )}
          </div>

          {/* Crisp 2-line Product Mission (uniform height across grid!) */}
          <p className="mt-3 line-clamp-2 min-h-[2.5rem] text-xs leading-relaxed text-[#57554e]">
            {obj.mission || 'Autonomous product workstream aligned to measurable customer goals.'}
          </p>

          {/* North Star Progress Block — Humanized Metric & Spaced Units */}
          {obj.north_star_metric && (
            <div className="mt-4 rounded-xl bg-[#faf9f6] p-3 ring-1 ring-[#efede7]">
              <div className="flex items-baseline justify-between gap-2 text-xs">
                <span className="truncate font-medium text-[#111110]">
                  {humanizeMetric(obj.north_star_metric)}
                </span>
                <span className="shrink-0 whitespace-nowrap font-semibold tabular-nums text-[#111110]">
                  {formatMetricValue(obj.north_star_current, obj.north_star_unit)}
                  <span className="font-normal text-[#8a877f]">
                    {' '}
                    / {formatMetricValue(obj.north_star_target, obj.north_star_unit)}
                  </span>
                </span>
              </div>
              <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-[#e5e3dc]">
                <div
                  className="h-full rounded-full bg-[#111110] transition-all"
                  style={{ width: `${Math.max(pct, pct > 0 ? 4 : 0)}%` }}
                />
              </div>
            </div>
          )}

          {/* Compact 4-Pillar Health Meter — click any pillar to open that product's Audit Reviews filtered to it! */}
          {audit && (
            <div className="mt-3.5 grid grid-cols-4 gap-2">
              {[
                { key: 'performance', label: 'Perf', score: audit.performance_score, tip: audit.performance_summary },
                { key: 'security_auth', label: 'Security', score: audit.security_auth_score, tip: audit.security_auth_summary },
                { key: 'cost_billing', label: 'Cost', score: audit.cost_billing_score, tip: audit.cost_billing_summary },
                { key: 'backlog_gap', label: 'Goals', score: audit.goal_alignment_score, tip: audit.goal_alignment_summary },
              ].map((p) => (
                <button
                  key={p.label}
                  type="button"
                  onClick={() => onSelectProduct(obj.id, p.key)}
                  title={`${p.tip} — Click to inspect ${p.label} audit recommendations`}
                  className="min-w-0 rounded-md p-1 -m-1 text-left transition hover:bg-[#f4f3ee]"
                >
                  <div className="flex items-center justify-between text-[10px]">
                    <span className="truncate text-[#8a877f]">{p.label}</span>
                    <span className={`font-semibold tabular-nums ${scoreTextTone(p.score)}`}>{p.score}</span>
                  </div>
                  <div className="mt-1 h-1 w-full overflow-hidden rounded-full bg-[#efede7]">
                    <div className={`h-full rounded-full ${scoreBarTone(p.score)}`} style={{ width: `${p.score}%` }} />
                  </div>
                </button>
              ))}
            </div>
          )}

          {/* #1 Active Challenge / Next Opportunity */}
          {topChallenge && (
            <div className="mt-3.5 flex items-center gap-2 rounded-lg border border-[#efede7] bg-[#faf9f6]/80 px-2.5 py-2 text-[11px]">
              <AlertCircle
                className={`h-3.5 w-3.5 shrink-0 ${
                  topChallenge.severity === 'high' || topChallenge.severity === 'critical'
                    ? 'text-[#d9481e]'
                    : 'text-[#9a5504]'
                }`}
              />
              <span className="min-w-0 flex-1 truncate text-[#111110]">{topChallenge.title}</span>
              <span className="shrink-0 text-[10px] font-medium text-[#8a877f]">
                {PILLAR_LABELS[topChallenge.pillar] || topChallenge.pillar}
              </span>
            </div>
          )}
        </div>

        {/* Clean Card Footer */}
        <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[#efede7] pt-3">
          <div className="flex items-center gap-2.5 text-[11px] text-[#57554e]">
            <span>{appBacklog.length} queued</span>
            <span>·</span>
            <span>{obj.kpis.length} KPIs</span>
            {audit && audit.findings.length > 0 && (
              <>
                <span>·</span>
                <span className="text-[#9a5504]">{audit.findings.length} gap{audit.findings.length === 1 ? '' : 's'}</span>
              </>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            {!readOnly && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction(`orca-${obj.id}`, async () => {
                    const res = await api.orcaHandoff({
                      kind: 'app',
                      repo_name: obj.repo_name,
                      app_name: obj.app_name,
                    });
                    if (!res.ok && res.fallback_deeplink) {
                      window.location.href = res.fallback_deeplink;
                    }
                    return res.message || `Opened ${obj.display_name} in Orca.`;
                  })
                }
                className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#57554e] transition hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
              >
                Orca
                <ExternalLink className="h-2.5 w-2.5" />
              </button>
            )}
            <button
              type="button"
              onClick={() => onSelectProduct(obj.id)}
              className="inline-flex items-center gap-1 rounded-lg bg-[#111110] px-2.5 py-1 text-[11px] font-medium text-white transition hover:bg-[#2a2a28]"
            >
              Open Studio
              <ChevronRight className="h-3 w-3" />
            </button>
          </div>
        </div>
      </article>
    );
  };

  return (
    <div className="mx-auto max-w-5xl space-y-6 pb-16">
      {/* Sleek Product-First Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div className="min-w-0">
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Autonomous Product Studio
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-[-0.02em] text-[#111110]">Products</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            {objectives.length} active product{objectives.length === 1 ? '' : 's'}
            {' · '}
            {buildingNowCount > 0 ? (
              <span className="font-medium text-[#0e6b44]">{buildingNowCount} building now</span>
            ) : (
              <span>fleet standing by</span>
            )}
            {' · '}
            {openReviewCount > 0 ? (
              <button
                type="button"
                onClick={onOpenReview}
                className="font-medium text-[#d9481e] underline decoration-[#d9481e]/40 underline-offset-2 hover:text-[#111110]"
              >
                {openReviewCount} awaiting review
              </button>
            ) : (
              <span>reviews clear</span>
            )}
          </p>
        </div>

        {!readOnly && (
          <div className="relative flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                void runAction('plan-next', async () => {
                  const repo = realProjects[0]?.name || '';
                  const r = await api.runObjectivePlanner(repo, false);
                  setProposals(r.proposals);
                  return `Self-Planner drafted ${r.proposals.length} goal-driven proposal(s) to move product KPIs.`;
                })
              }
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#111110] px-3.5 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28] disabled:opacity-50"
            >
              <Sparkles className="h-3.5 w-3.5 text-[#d9481e]" />
              {busy === 'plan-next' ? 'Planning…' : 'Self-Plan Next Cycle'}
            </button>

            <div className="relative">
              <button
                type="button"
                onClick={() => setMenuOpen((v) => !v)}
                className="inline-flex items-center gap-1 rounded-xl border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] transition hover:border-[#111110]"
              >
                Actions
                <ChevronDown className="h-3.5 w-3.5 text-[#8a877f]" />
              </button>
              {menuOpen && (
                <div className="absolute right-0 z-20 mt-1.5 w-52 overflow-hidden rounded-xl border border-[#e5e3dc] bg-white py-1 shadow-[0_12px_32px_rgba(17,17,16,0.1)]">
                  <button
                    type="button"
                    onClick={() =>
                      void runAction('audit-all', async () => {
                        const r = await api.runPillarAudits('', false);
                        return `Refreshed 4-pillar health scores across ${r.report.audits.length} workspace(s).`;
                      })
                    }
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs text-[#111110] hover:bg-[#f4f3ee]"
                  >
                    <ShieldCheck className="h-3.5 w-3.5 text-[#0e6b44]" />
                    Run 4-Pillar Health Audit
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      void runAction('sync-gh', async () => {
                        const r = await api.triggerFactoryTick('');
                        return `Synced GitHub: ${(r.report.prs_reconciled?.length ?? 0)} reconciled, ${r.report.ai_ready_queued.length} queued.`;
                      })
                    }
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs text-[#111110] hover:bg-[#f4f3ee]"
                  >
                    <RefreshCw className="h-3.5 w-3.5 text-[#57554e]" />
                    Sync GitHub &amp; PRs
                  </button>
                  <button
                    type="button"
                    onClick={() =>
                      void runAction('sync-orca', async () => {
                        const r = await api.syncOrcaWorkspaces();
                        return `Synced ${r.sync.workspaces_ensured.length} product workspace(s) in Orca.`;
                      })
                    }
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs text-[#111110] hover:bg-[#f4f3ee]"
                  >
                    <Layers className="h-3.5 w-3.5 text-[#d9481e]" />
                    Sync Orca Workspaces
                  </button>
                  <div className="my-1 border-t border-[#efede7]" />
                  <button
                    type="button"
                    onClick={() => {
                      setMenuOpen(false);
                      onNewProject();
                    }}
                    className="flex w-full items-center gap-2 px-3.5 py-2 text-left text-xs font-medium text-[#111110] hover:bg-[#f4f3ee]"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    Connect Repository
                  </button>
                </div>
              )}
            </div>
          </div>
        )}
      </div>

      {notice && (
        <div
          role={notice.startsWith('Error:') ? 'alert' : 'status'}
          className={`sticky top-3 z-30 flex items-center justify-between gap-3 rounded-xl border px-4 py-2.5 text-xs shadow-[0_6px_20px_rgba(17,17,16,0.08)] ${
            notice.startsWith('Error:')
              ? 'border-[#f4b4ae] bg-[#fdeceb] text-[#b42318]'
              : 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
          }`}
        >
          <span className="min-w-0 font-medium">{notice}</span>
          <button
            type="button"
            onClick={() => setNotice(null)}
            className="shrink-0 font-semibold opacity-75 hover:opacity-100"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Self-Planned Proposals Preview Drawer (appears immediately when user clicks Self-Plan Next Cycle) */}
      {proposals.length > 0 && (
        <section className="rounded-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_4px_16px_rgba(17,17,16,0.04)]">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
                <Sparkles className="h-4 w-4 text-[#d9481e]" />
                Self-Planned Goal Proposals ({proposals.length})
              </h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                Generated from current North Star &amp; KPI gaps. Approve to create backlog tickets for human triage.
              </p>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setProposals([])}
                className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#57554e] hover:text-[#111110]"
              >
                Close
              </button>
              {!readOnly && realProjects[0] && (
                <button
                  type="button"
                  disabled={busy !== null}
                  onClick={() =>
                    void runAction('create-plan', async () => {
                      const r = await api.runObjectivePlanner(realProjects[0]!.name, true);
                      setProposals(r.proposals);
                      return `Created ${r.proposals.filter((x) => x.created).length} backlog ticket(s) on GitHub.`;
                    })
                  }
                  className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
                >
                  Create Backlog Tickets
                  <ArrowRight className="h-3.5 w-3.5" />
                </button>
              )}
            </div>
          </div>
          <div className="mt-3 divide-y divide-[#efede7]">
            {proposals.map((p, i) => (
              <div key={i} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                      {productDisplayName(p.app_name, objectives, p.repo_name)}
                    </span>
                    {p.evolution_action && (
                      <span
                        className={`rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase ${
                          p.evolution_action === 'distribute'
                            ? 'bg-[#f3e8ff] text-[#6b21a8]'
                            : p.evolution_action === 'remove' || p.evolution_action === 'simplify'
                              ? 'bg-[#fff7ed] text-[#9a3412]'
                              : 'bg-[#e7f4ee] text-[#0e6b44]'
                        }`}
                      >
                        {p.evolution_action}
                      </span>
                    )}
                    {p.execution_mode === 'co_pilot' && (
                      <span className="rounded bg-white px-1.5 py-0.5 text-[10px] font-semibold text-[#6b21a8] ring-1 ring-[#e9d5ff]">
                        Co-Pilot
                      </span>
                    )}
                    <span className="font-medium text-[#111110]">{p.title}</span>
                  </div>
                  <p className="mt-0.5 text-[11px] text-[#57554e]">{p.expected_impact}</p>
                </div>
                {p.created ? (
                  <span className="shrink-0 whitespace-nowrap rounded-full bg-[#e7f4ee] px-2.5 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                    Created #{p.github_number}
                  </span>
                ) : !readOnly ? (
                  <div className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        void runAction(`p-nh-${i}`, async () => {
                          const r = await api.dispatchPlannerProposal(p, false);
                          setProposals((prev) => prev.map((x, idx) => (idx === i ? r.proposal : x)));
                          return `Added #${r.proposal.github_number} to backlog.`;
                        })
                      }
                      className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2 py-1 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                    >
                      Backlog
                    </button>
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        void runAction(`p-air-${i}`, async () => {
                          const r = await api.dispatchPlannerProposal(p, true);
                          setProposals((prev) => prev.map((x, idx) => (idx === i ? r.proposal : x)));
                          return `Queued autonomous build #${r.proposal.github_number}${r.job ? ` (${r.job.id})` : ''}.`;
                        })
                      }
                      className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-2 py-1 text-[10px] font-medium text-white hover:opacity-90"
                    >
                      Build Now
                      <ArrowRight className="h-2.5 w-2.5" />
                    </button>
                  </div>
                ) : (
                  <span className="shrink-0 whitespace-nowrap rounded-full bg-[#fef4e5] px-2.5 py-0.5 text-[10px] font-semibold text-[#9a5504]">
                    {p.predicted_risk} risk
                  </span>
                )}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Live Active Autonomous Builds Banner (shows picked-up ai-ready tickets immediately on Home!) */}
      {activeJobs.length > 0 && (
        <section className="rounded-2xl border border-[#b7e2cd] bg-[#e7f4ee]/45 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-xs font-semibold text-[#0e6b44]">
              Autonomous Fleet Working Now ({activeJobs.length})
            </div>
            <button
              type="button"
              onClick={onOpenReview}
              className="text-[11px] font-medium text-[#0e6b44] underline hover:text-[#111110]"
            >
              View Review &amp; Queue →
            </button>
          </div>
          <div className="mt-2.5 space-y-2">
            {activeJobs.slice(0, 3).map((j) => (
              <ActiveBuildCard
                key={j.id}
                job={j}
                objectives={objectives}
                readOnly={readOnly}
                onRefresh={onRefresh}
                onNotice={setNotice}
              />
            ))}
          </div>
        </section>
      )}

      {/* Primary Product Portfolio Grid */}
      {objectives.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-[#d4d1c7] bg-white p-10 text-center">
          <Layers className="mx-auto h-8 w-8 text-[#8a877f]" />
          <h2 className="mt-3 text-base font-semibold text-[#111110]">No products discovered yet</h2>
          <p className="mx-auto mt-1 max-w-md text-xs text-[#57554e]">
            Connect a repository to automatically discover your products, track North Star goals, and start autonomous building.
          </p>
          {!readOnly && (
            <button
              type="button"
              onClick={onNewProject}
              className="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-[#111110] px-4 py-2 text-xs font-medium text-white hover:bg-[#2a2a28]"
            >
              <Plus className="h-3.5 w-3.5 text-[#d9481e]" />
              Connect Repository
            </button>
          )}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {objectives.map((obj, idx) => renderProductCard(obj, idx))}
        </div>
      )}

      {/* Cross-Portfolio Actionable Audit Recommendations (Filterable by Performance, Security, Cost, Goals) */}
      {fleetChallenges.length > 0 && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
                <Zap className="h-4 w-4 text-[#d9481e]" />
                Actionable Audit Recommendations ({fleetChallenges.length})
              </h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                Create a GitHub issue for review or pick up directly as <code className="rounded bg-[#f4f3ee] px-1 text-[11px]">ai-ready</code> to dispatch an autonomous PR.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  ['', 'All', fleetChallenges.length],
                  ['performance', 'Performance', fleetChallenges.filter((c) => c.finding.pillar === 'performance').length],
                  ['security_auth', 'Security', fleetChallenges.filter((c) => c.finding.pillar === 'security_auth').length],
                  ['cost_billing', 'Cost', fleetChallenges.filter((c) => c.finding.pillar === 'cost_billing').length],
                  ['backlog_gap', 'Goals', fleetChallenges.filter((c) => c.finding.pillar === 'backlog_gap').length],
                ] as const
              ).map(([key, label, count]) => (
                <button
                  key={key || 'all'}
                  type="button"
                  onClick={() => setChallengePillar(key)}
                  className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition ${
                    challengePillar === key
                      ? 'bg-[#111110] text-white'
                      : 'border border-[#e5e3dc] bg-[#faf9f6] text-[#57554e] hover:border-[#111110] hover:text-[#111110]'
                  }`}
                >
                  {label}
                  <span className={`tabular-nums text-[10px] ${challengePillar === key ? 'text-[#d4d1c7]' : 'text-[#8a877f]'}`}>
                    {count}
                  </span>
                </button>
              ))}
            </div>
          </div>

          <div className="mt-3 divide-y divide-[#efede7]">
            {fleetChallenges
              .filter((item) => !challengePillar || item.finding.pillar === challengePillar)
              .slice(0, 8)
              .map((item) => {
                const f = item.finding;
                const hasIssue = Boolean(f.github_issue_number);
                return (
                  <div
                    key={`${item.repoName}-${item.appName}-${f.id}`}
                    className="flex flex-wrap items-start justify-between gap-3 py-3.5 first:pt-1 last:pb-0"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="rounded-md bg-[#f4f3ee] px-2 py-0.5 text-[10px] font-semibold text-[#111110]">
                          {item.productName}
                        </span>
                        <span className="rounded-md border border-[#e5e3dc] bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#57554e]">
                          {PILLAR_LABELS[f.pillar] || f.pillar}
                        </span>
                        <span
                          className={`rounded-full px-1.5 py-0.5 text-[10px] font-semibold uppercase ${
                            f.severity === 'high' || f.severity === 'critical'
                              ? 'bg-[#fdeceb] text-[#b42318]'
                              : 'bg-[#fef4e5] text-[#9a5504]'
                          }`}
                        >
                          {f.severity}
                        </span>
                        {hasIssue && (
                          <a
                            href={f.github_issue_url || `https://github.com/${item.repoName}/issues/${f.github_issue_number}`}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-1 rounded-full bg-[#fef4e5] px-2 py-0.5 font-mono-code text-[10px] font-semibold text-[#9a5504] hover:underline"
                          >
                            GH #{f.github_issue_number} · needs-human
                            <ExternalLink className="h-2.5 w-2.5" />
                          </a>
                        )}
                      </div>
                      <div className="mt-1 text-xs font-semibold text-[#111110]">{f.title}</div>
                      <p className="mt-0.5 text-[11px] leading-relaxed text-[#57554e]">
                        {f.recommendation || f.detail}
                      </p>
                      {(f.evidence || f.expected_impact) && (
                        <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[10px]">
                          {f.evidence && <span className="font-mono-code text-[#8a877f]">{f.evidence}</span>}
                          {f.expected_impact && <span className="font-medium text-[#0e6b44]">{f.expected_impact}</span>}
                        </div>
                      )}
                    </div>

                    {!readOnly && (
                      <div className="flex shrink-0 items-center gap-1.5">
                        {!hasIssue && (
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              void runAction(`ch-nh-${item.repoName}-${item.appName}-${f.id}`, async () => {
                                const r = await api.promoteAuditGap({
                                  repo_name: item.repoName,
                                  app_name: item.appName,
                                  finding_id: f.id,
                                  finding_title: f.title,
                                  ai_ready: false,
                                });
                                return r.finding.github_issue_number
                                  ? `Created GH #${r.finding.github_issue_number} (needs-human).`
                                  : `Added "${f.title}" to backlog.`;
                              })
                            }
                            className="whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                          >
                            {busy === `ch-nh-${item.repoName}-${item.appName}-${f.id}` ? 'Creating…' : 'Create GH Issue'}
                          </button>
                        )}
                        <button
                          type="button"
                          disabled={busy !== null}
                          onClick={() =>
                            void runAction(`ch-air-${item.repoName}-${item.appName}-${f.id}`, async () => {
                              const r = await api.promoteAuditGap({
                                repo_name: item.repoName,
                                app_name: item.appName,
                                finding_id: f.id,
                                finding_title: f.title,
                                ai_ready: true,
                              });
                              return hasIssue
                                ? `Marked #${r.finding.github_issue_number} ai-ready & queued worker job${r.job ? ` (${r.job.id})` : ''}.`
                                : `Created GH #${r.finding.github_issue_number || ''} as ai-ready & queued build${r.job ? ` (${r.job.id})` : ''}.`;
                            })
                          }
                          className="inline-flex whitespace-nowrap items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-[11px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                        >
                          {busy === `ch-air-${item.repoName}-${item.appName}-${f.id}`
                            ? 'Dispatching…'
                            : hasIssue
                              ? 'Mark ai-ready & Pick Up'
                              : 'Pick Up Now'}
                          <ArrowRight className="h-3 w-3" />
                        </button>
                      </div>
                    )}
                  </div>
                );
              })}
          </div>
        </section>
      )}
    </div>
  );
}
