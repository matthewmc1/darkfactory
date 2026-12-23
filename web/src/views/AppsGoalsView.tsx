import {
  ArrowRight,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  FolderGit2,
  Layers,
  RefreshCw,
  Rocket,
  ShieldCheck,
  Sparkles,
  Target,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import type {
  AppObjective,
  FactoryProject,
  FactoryStatusResponse,
  OrcaRuntimeStatus,
  PlannedTicketProposal,
  ProjectIssue,
  WorkstreamAudit,
} from '../types';

interface Props {
  projects: FactoryProject[];
  factory: FactoryStatusResponse | null;
  orca?: OrcaRuntimeStatus | null;
  readOnly: boolean;
  onRefresh: () => void;
  onNewProject: () => void;
}

function issueMatchesApp(iss: ProjectIssue, appName: string): boolean {
  const lowApp = appName.toLowerCase();
  for (const l of iss.labels ?? []) {
    if (l.toLowerCase().trim() === `app:${lowApp}`) return true;
  }
  return iss.title.toLowerCase().startsWith(`[${lowApp}]`);
}

function scoreColor(score: number): string {
  if (score >= 80) return 'text-[#0e6b44] bg-[#e7f4ee] border-[#b7e2cd]';
  if (score >= 60) return 'text-[#9a5504] bg-[#fef4e5] border-[#f4d7aa]';
  return 'text-[#b42318] bg-[#fdeceb] border-[#f6c5c2]';
}

const pillarLabel: Record<string, string> = {
  performance: 'Perf',
  security_auth: 'Sec & Auth',
  cost_billing: 'Cost & Billing',
  backlog_gap: 'Goal Gap',
};

export function AppsGoalsView({ projects, factory, orca, readOnly, onRefresh, onNewProject }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [repoFilter, setRepoFilter] = useState<string>('');
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);
  const [expandedGaps, setExpandedGaps] = useState<Record<string, boolean>>({});

  const realProjects = projects.filter((p) => !p.name.startsWith('org/'));
  const filteredProjects = realProjects.filter((p) => !repoFilter || p.name === repoFilter);
  const allObjectives = factory?.objectives ?? [];
  const allAudits = factory?.audits ?? [];
  const allPRs = (factory?.pr_reviews ?? []).filter(
    (p) => p.state === 'escalated_human' || p.state === 'pending_review',
  );
  const allNeedsHuman = factory?.needs_human_issues ?? [];
  const allAIReady = factory?.ai_ready_issues ?? [];
  const orcaWorkspaces = orca?.workspaces ?? [];
  const orcaRepos = orca?.repos ?? [];
  const targetRepo = repoFilter || realProjects[0]?.name || '';

  const findAudit = (repoName: string, appName = ''): WorkstreamAudit | undefined =>
    allAudits.find((a) => a.repo_name === repoName && (a.app_name || '') === appName);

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

  const hasAppWorkspaceInOrca = (repoLocalPath: string | undefined, appName: string) => {
    const repo = orcaRepos.find((r) => repoLocalPath && r.path === repoLocalPath);
    const lowApp = appName.toLowerCase();
    return orcaWorkspaces.some((w) => {
      if (w.is_main_worktree || w.is_archived) return false;
      if (repo && w.repo_id !== repo.id) return false;
      return (
        w.display_name.toLowerCase().includes(`apps/${lowApp}`) ||
        w.path.toLowerCase().endsWith(`/app-${lowApp}`) ||
        (w.branch ?? '').toLowerCase().endsWith(`app-${lowApp}`)
      );
    });
  };

  const openInOrca = (
    key: string,
    payload: { kind: 'app' | 'issue' | 'pr'; id?: string; repo_name: string; app_name?: string; issue_number?: number },
  ) =>
    runAction(key, async () => {
      const res = await api.orcaHandoff(payload);
      if (!res.ok && res.fallback_deeplink) {
        window.location.href = res.fallback_deeplink;
      }
      return res.message || `Opened workspace in Orca (${res.action}).`;
    });

  const renderPillarScorecard = (audit: WorkstreamAudit | undefined, compact = false) => {
    if (!audit) return null;
    const gapKey = audit.id;
    const isOpen = Boolean(expandedGaps[gapKey]);
    const findings = audit.findings ?? [];

    return (
      <div className={`${compact ? 'mt-2.5' : 'mt-3.5'} rounded-lg border border-[#efede7] bg-[#faf9f6] p-2.5`}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
            <span
              title={`Overall weighted health (${new Date(audit.audited_at).toLocaleString()})`}
              className={`rounded-md border px-2 py-0.5 font-semibold tabular-nums ${scoreColor(audit.overall_score)}`}
            >
              Score {audit.overall_score}
            </span>
            <span
              title={audit.performance_summary}
              className="rounded-md border border-[#e5e3dc] bg-white px-1.5 py-0.5 font-medium tabular-nums text-[#111110]"
            >
              Perf <strong className={audit.performance_score >= 80 ? 'text-[#0e6b44]' : audit.performance_score >= 60 ? 'text-[#9a5504]' : 'text-[#b42318]'}>{audit.performance_score}</strong>
            </span>
            <span
              title={audit.security_auth_summary}
              className="rounded-md border border-[#e5e3dc] bg-white px-1.5 py-0.5 font-medium tabular-nums text-[#111110]"
            >
              Sec &amp; Auth <strong className={audit.security_auth_score >= 80 ? 'text-[#0e6b44]' : audit.security_auth_score >= 60 ? 'text-[#9a5504]' : 'text-[#b42318]'}>{audit.security_auth_score}</strong>
            </span>
            <span
              title={audit.cost_billing_summary}
              className="rounded-md border border-[#e5e3dc] bg-white px-1.5 py-0.5 font-medium tabular-nums text-[#111110]"
            >
              Cost &amp; Billing <strong className={audit.cost_billing_score >= 80 ? 'text-[#0e6b44]' : audit.cost_billing_score >= 60 ? 'text-[#9a5504]' : 'text-[#b42318]'}>{audit.cost_billing_score}</strong>
            </span>
            <span
              title={audit.goal_alignment_summary}
              className="rounded-md border border-[#e5e3dc] bg-white px-1.5 py-0.5 font-medium tabular-nums text-[#111110]"
            >
              Goals <strong className={audit.goal_alignment_score >= 80 ? 'text-[#0e6b44]' : audit.goal_alignment_score >= 60 ? 'text-[#9a5504]' : 'text-[#b42318]'}>{audit.goal_alignment_score}</strong>
            </span>
          </div>

          {findings.length > 0 && (
            <button
              type="button"
              onClick={() => setExpandedGaps((prev) => ({ ...prev, [gapKey]: !prev[gapKey] }))}
              className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2 py-0.5 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
            >
              Audit Gaps ({findings.length})
              {isOpen ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
            </button>
          )}
        </div>

        {isOpen && findings.length > 0 && (
          <div className="mt-2.5 space-y-2 border-t border-[#e5e3dc] pt-2.5">
            {findings.map((f) => (
              <div
                key={f.id}
                className="flex flex-wrap items-start justify-between gap-2 rounded-md border border-[#e5e3dc] bg-white p-2 text-xs"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                      {pillarLabel[f.pillar] || f.pillar}
                    </span>
                    <span
                      className={`rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase ${
                        f.severity === 'high' || f.severity === 'critical'
                          ? 'bg-[#fdeceb] text-[#b42318]'
                          : f.severity === 'medium'
                            ? 'bg-[#fef4e5] text-[#9a5504]'
                            : 'bg-[#f4f3ee] text-[#57554e]'
                      }`}
                    >
                      {f.severity}
                    </span>
                    <span className="font-medium text-[#111110]">{f.title}</span>
                  </div>
                  <p className="mt-0.5 text-[11px] text-[#57554e]">{f.detail}</p>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  {f.github_issue_number ? (
                    <a
                      href={f.github_issue_url || '#'}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1 rounded bg-[#e7f4ee] px-2 py-1 text-[10px] font-semibold text-[#0e6b44]"
                    >
                      #{f.github_issue_number}
                      <ExternalLink className="h-2.5 w-2.5" />
                    </a>
                  ) : !readOnly ? (
                    <>
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          runAction(`gap-nh-${audit.id}-${f.id}`, async () => {
                            const r = await api.promoteAuditGap({
                              repo_name: audit.repo_name,
                              app_name: audit.app_name,
                              finding_id: f.id,
                              ai_ready: false,
                            });
                            return r.finding.github_issue_number
                              ? `Opened backlog ticket #${r.finding.github_issue_number} for "${f.title}".`
                              : `Recorded backlog gap "${f.title}".`;
                          })
                        }
                        className="rounded border border-[#e5e3dc] bg-[#faf9f6] px-2 py-1 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                      >
                        Raise Ticket
                      </button>
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          runAction(`gap-air-${audit.id}-${f.id}`, async () => {
                            const r = await api.promoteAuditGap({
                              repo_name: audit.repo_name,
                              app_name: audit.app_name,
                              finding_id: f.id,
                              ai_ready: true,
                            });
                            return `Promoted "${f.title}" -> ai-ready${r.job ? ` (job ${r.job.id})` : ''}.`;
                          })
                        }
                        className="inline-flex items-center gap-1 rounded bg-[#0e6b44] px-2 py-1 text-[10px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                      >
                        ai-ready
                        <ArrowRight className="h-2.5 w-2.5" />
                      </button>
                    </>
                  ) : null}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    );
  };

  const renderAppWorkspaceCard = (repo: FactoryProject, obj: AppObjective) => {
    const appAudit = findAudit(obj.repo_name, obj.app_name);
    const pct =
      obj.north_star_target > 0
        ? Math.min(100, Math.round((obj.north_star_current / obj.north_star_target) * 100))
        : 0;
    const appPRs = allPRs.filter(
      (pr) =>
        pr.repo_name === obj.repo_name &&
        (pr.app_name === obj.app_name ||
          (pr.touched_paths ?? []).some((tp) => tp.replace(/^\.\//, '').startsWith(`apps/${obj.app_name}/`))),
    );
    const appNeedsHuman = allNeedsHuman.filter(
      (iss) => iss.repo_name === obj.repo_name && issueMatchesApp(iss, obj.app_name),
    );
    const appAIReady = allAIReady.filter(
      (iss) => iss.repo_name === obj.repo_name && issueMatchesApp(iss, obj.app_name),
    );
    const activeInOrca = hasAppWorkspaceInOrca(repo.local_path, obj.app_name);

    return (
      <div key={obj.id} className="flex flex-col justify-between rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div>
          <div className="flex items-start justify-between gap-2">
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <Target className="h-4 w-4 text-[#d9481e]" />
                <h3 className="text-base font-semibold text-[#111110]">{obj.display_name}</h3>
                <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 font-mono-code text-[10px] text-[#57554e]">
                  apps/{obj.app_name}
                </span>
                {activeInOrca && (
                  <span className="inline-flex items-center gap-1 rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                    <CheckCircle2 className="h-2.5 w-2.5" />
                    Orca Workspace
                  </span>
                )}
              </div>
              <div className="mt-0.5 font-mono-code text-[11px] text-[#8a877f]">
                {obj.manifest_path} · {obj.portfolio_weight}% weight
              </div>
            </div>
            <div className="text-right">
              <div className="text-[10px] font-semibold uppercase text-[#8a877f]">KPI Gap</div>
              <div className="text-lg font-semibold tabular-nums text-[#d9481e]">{obj.gap_score}</div>
            </div>
          </div>

          <p className="mt-2.5 text-xs leading-relaxed text-[#57554e]">{obj.mission}</p>

          {/* Per-App Workspace Live Task/PR Counts */}
          <div className="mt-3 flex flex-wrap gap-1.5 text-[11px]">
            <span className="rounded-md bg-[#f4f3ee] px-2 py-0.5 font-medium text-[#111110]">
              {appPRs.length} open PR{appPRs.length === 1 ? '' : 's'}
            </span>
            <span className="rounded-md bg-[#fef4e5] px-2 py-0.5 font-medium text-[#9a5504]">
              {appNeedsHuman.length} needs-human
            </span>
            <span className="rounded-md bg-[#e7f4ee] px-2 py-0.5 font-medium text-[#0e6b44]">
              {appAIReady.length} ai-ready
            </span>
          </div>

          {/* 4-Pillar Periodic Review Scorecard: Perf · Sec & Auth · Cost & Billing · Goals */}
          {renderPillarScorecard(appAudit)}

          {obj.north_star_metric && (
            <div className="mt-3.5 rounded-lg bg-[#faf9f6] p-3 ring-1 ring-[#efede7]">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium text-[#111110]">North Star · {obj.north_star_metric}</span>
                <span className="tabular-nums font-semibold text-[#111110]">
                  {obj.north_star_current}{obj.north_star_unit} / {obj.north_star_target}{obj.north_star_unit}
                </span>
              </div>
              <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[#e5e3dc]">
                <div className="h-full rounded-full bg-[#111110]" style={{ width: `${pct}%` }} />
              </div>
            </div>
          )}

          {obj.kpis.length > 0 && (
            <div className="mt-3 space-y-1.5">
              {obj.kpis.map((k) => (
                <div key={k.id} className="flex items-center justify-between gap-2 text-xs">
                  <span className="truncate text-[#57554e]">
                    <span className="mr-1.5 rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-medium text-[#8a877f]">
                      {k.workstream || 'product'}
                    </span>
                    {k.label}
                  </span>
                  <span className="shrink-0 tabular-nums font-medium text-[#111110]">
                    {k.current}{k.unit} → {k.target}{k.unit}
                  </span>
                </div>
              ))}
            </div>
          )}

          {/* Top Open Tickets Scoped to This App Workspace */}
          {appNeedsHuman.length > 0 && (
            <div className="mt-3.5 border-t border-[#efede7] pt-3">
              <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                Workspace Tickets ({appNeedsHuman.length})
              </div>
              <div className="mt-1.5 space-y-1.5">
                {appNeedsHuman.slice(0, 3).map((iss) => (
                  <div key={iss.id} className="flex items-center justify-between gap-2 text-xs">
                    <span className="truncate text-[#111110]">
                      <span className="mr-1 font-mono-code text-[10px] text-[#8a877f]">#{iss.github_number}</span>
                      {iss.title}
                    </span>
                    {!readOnly && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          void openInOrca(`orca-app-iss-${iss.id}`, {
                            kind: 'issue',
                            id: iss.id,
                            repo_name: iss.repo_name,
                            app_name: obj.app_name,
                            issue_number: iss.github_number,
                          })
                        }
                        className="shrink-0 rounded border border-[#e5e3dc] bg-[#faf9f6] px-1.5 py-0.5 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                      >
                        Orca
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[#efede7] pt-3 text-[11px] text-[#8a877f]">
          <span>SLO p95 ≤ {obj.slo_guardrails.p95_latency_ms}ms · err ≤ {obj.slo_guardrails.error_rate_max_pct}%</span>
          <div className="flex items-center gap-2">
            <span className="font-mono-code">svc: {obj.observability.gcp_service || obj.app_name}</span>
            {!readOnly && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void openInOrca(`orca-app-${obj.id}`, {
                    kind: 'app',
                    repo_name: obj.repo_name,
                    app_name: obj.app_name,
                  })
                }
                className="inline-flex items-center gap-1 rounded-md border border-[#111110] bg-[#111110] px-2.5 py-1 text-[11px] font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
              >
                {busy === `orca-app-${obj.id}`
                  ? 'Opening…'
                  : activeInOrca
                    ? 'Continue in Orca'
                    : 'Open in Orca'}
                <ExternalLink className="h-2.5 w-2.5" />
              </button>
            )}
          </div>
        </div>
      </div>
    );
  };

  return (
    <div className="mx-auto max-w-5xl space-y-6 pb-16">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Repositories → Per-App Workspaces & Objective Functions
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-[#111110]">Apps & Workspaces</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Every <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">apps/*/objective.yaml</code> runs as its own isolated workspace in Orca with KPI targets, SLO guardrails, and scoped tickets.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            aria-label="Filter apps by repository"
            value={repoFilter}
            onChange={(e) => setRepoFilter(e.target.value)}
            className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-2 text-xs font-medium text-[#111110]"
          >
            <option value="">All Repos ({realProjects.length})</option>
            {realProjects.map((p) => (
              <option key={p.id} value={p.name}>
                {p.name}
              </option>
            ))}
          </select>

          {!readOnly && (
            <>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('orca-sync', async () => {
                    const r = await api.syncOrcaWorkspaces();
                    return `Synced ${r.sync.repos_ensured.length} repo(s) and ${r.sync.workspaces_ensured.length} app workspace(s) into Orca.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#111110] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:bg-[#f4f3ee] disabled:opacity-50"
              >
                <Layers className="h-3.5 w-3.5 text-[#d9481e]" />
                {busy === 'orca-sync' ? 'Syncing Orca…' : 'Sync Orca Workspaces'}
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('pillar-audit', async () => {
                    const r = await api.runPillarAudits(repoFilter, false);
                    return `Audited ${r.report.audits.length} repo/app workspace(s) across Performance, Security & Auth, Cost & Billing, and Goals.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <ShieldCheck className="h-3.5 w-3.5 text-[#0e6b44]" />
                {busy === 'pillar-audit' ? 'Auditing…' : 'Run Pillar Audit'}
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('scan', async () => {
                    const r = await api.scanObjectives(repoFilter);
                    return `Scanned ${r.objectives.length} app objective manifest(s).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                Scan
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('preview', async () => {
                    const r = await api.runObjectivePlanner(targetRepo, false);
                    setProposals(r.proposals);
                    return `Objective Planner drafted ${r.proposals.length} KPI-gap proposal(s) (preview).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5 text-[#d9481e]" />
                Preview Plan
              </button>
              <button
                type="button"
                onClick={onNewProject}
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-2 text-xs font-medium text-white hover:bg-[#2a2a28]"
              >
                <Rocket className="h-3.5 w-3.5 text-[#d9481e]" />
                Add Repo
              </button>
            </>
          )}
        </div>
      </div>

      {notice && (
        <div className="flex items-center justify-between rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110]">
          <span>{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* Repository -> Per-App Workspaces Hierarchy */}
      <div className="space-y-6">
        {filteredProjects.map((repo) => {
          const repoObjectives = allObjectives.filter((o) => o.repo_name === repo.name);
          const repoAudit = findAudit(repo.name, '');
          const repoPRs = allPRs.filter((p) => p.repo_name === repo.name);
          const repoIssues = allNeedsHuman.filter((i) => i.repo_name === repo.name);
          const repoInOrca = orcaRepos.some((r) => repo.local_path && r.path === repo.local_path);

          return (
            <section key={repo.id} className="space-y-3 rounded-2xl border border-[#e5e3dc] bg-[#f7f6f1] p-4 sm:p-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="flex flex-wrap items-center gap-2">
                    <FolderGit2 className="h-4 w-4 text-[#111110]" />
                    <h2 className="text-base font-semibold text-[#111110]">{repo.name}</h2>
                    {repoInOrca && (
                      <span className="rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                        Synced in Orca
                      </span>
                    )}
                    <span className="rounded bg-white px-1.5 py-0.5 text-[10px] text-[#57554e] ring-1 ring-[#e5e3dc]">
                      {repoObjectives.length > 0 ? `${repoObjectives.length} app workspaces` : 'Single-repo workspace'}
                    </span>
                  </div>
                  <div className="mt-0.5 font-mono-code text-[11px] text-[#8a877f]">
                    {repo.local_path || 'No local path configured'} · {repoPRs.length} open PRs · {repoIssues.length} needs-human
                  </div>
                </div>

                {!readOnly && (
                  <div className="flex flex-wrap items-center gap-1.5">
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        runAction(`sync-${repo.id}`, async () => {
                          const r = await api.triggerFactoryTick(repo.name);
                          return `Synced ${repo.name}: ${(r.report.prs_reconciled?.length ?? 0)} PRs reconciled, ${r.report.ai_ready_queued.length} queued.`;
                        })
                      }
                      className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
                    >
                      Sync GitHub
                    </button>
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        runAction(`labels-${repo.id}`, async () => {
                          const r = await api.initFactoryLabels(repo.github_repo || repo.name);
                          return `Initialized ${r.labels} factory labels on ${r.repo}.`;
                        })
                      }
                      className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                    >
                      Init Labels
                    </button>
                    {repoObjectives.length === 0 && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          void openInOrca(`orca-repo-${repo.id}`, {
                            kind: 'app',
                            repo_name: repo.name,
                            app_name: repo.display_name || repo.name.split('/')[1] || 'main',
                          })
                        }
                        className="inline-flex items-center gap-1 rounded-lg bg-[#111110] px-2.5 py-1.5 text-[11px] font-medium text-white hover:bg-[#2a2a28]"
                      >
                        Open in Orca
                        <ExternalLink className="h-2.5 w-2.5" />
                      </button>
                    )}
                  </div>
                )}
              </div>

              {renderPillarScorecard(repoAudit, true)}

              {repoObjectives.length > 0 ? (
                <div className="grid gap-4 md:grid-cols-2">
                  {repoObjectives.map((obj) => renderAppWorkspaceCard(repo, obj))}
                </div>
              ) : (
                <div className="rounded-xl border border-dashed border-[#d9d6cc] bg-white p-4 text-xs text-[#57554e]">
                  No <code className="rounded bg-[#f4f3ee] px-1">apps/*/objective.yaml</code> manifests in {repo.name} — managed as a single repository workspace ({repo.adr_accepted} ADRs · {repo.guardrail_profile} guardrails).
                </div>
              )}
            </section>
          );
        })}
      </div>

      {/* Planner Preview Drawer */}
      {proposals.length > 0 && (
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold text-[#111110]">
              Objective Planner Proposals ({proposals.length})
            </h2>
            {!readOnly && targetRepo && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('pitch', async () => {
                    const r = await api.runObjectivePlanner(targetRepo, true);
                    setProposals(r.proposals);
                    return `Opened ${r.proposals.filter((x) => x.created).length} needs-human ticket(s) on ${targetRepo}.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
              >
                <Bot className="h-3.5 w-3.5 text-[#d9481e]" />
                Create `needs-human` Issues on GitHub
              </button>
            )}
          </div>
          <div className="mt-3 divide-y divide-[#efede7]">
            {proposals.map((p, idx) => (
              <div key={idx} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                <div>
                  <div className="font-medium text-[#111110]">{p.title}</div>
                  <div className="text-[11px] text-[#57554e]">{p.expected_impact}</div>
                </div>
                <span className="rounded-full bg-[#fef4e5] px-2 py-0.5 text-[10px] font-semibold text-[#9a5504]">
                  {p.created ? `Created #${p.github_number}` : `needs-human · ${p.predicted_risk}`}
                </span>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
