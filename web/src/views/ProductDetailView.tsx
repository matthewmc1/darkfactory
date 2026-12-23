import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  GitPullRequest,
  ShieldCheck,
  Sparkles,
  Target,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { AutomationSessionList } from '../components/AutomationSessionList';
import {
  PILLAR_LABELS,
  dedupeAutomationSessions,
  formatMetricValue,
  humanizeMetric,
  inferIssueApp,
  inferPRApp,
  progressPercent,
  scoreBadgeTone,
  scoreBarTone,
  scoreTextTone,
  tldrSummary,
} from '../lib/format';
import type { AppObjective, FactoryStatusResponse, PlannedTicketProposal } from '../types';

interface Props {
  objective: AppObjective;
  factory: FactoryStatusResponse | null;
  readOnly: boolean;
  onBack: () => void;
  onRefresh: () => void;
}

export function ProductDetailView({ objective, factory, readOnly, onBack, onRefresh }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showTech, setShowTech] = useState(false);
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);

  const audit = (factory?.audits ?? []).find(
    (a) => a.repo_name === objective.repo_name && (a.app_name || '') === objective.app_name,
  );
  const appPRs = (factory?.pr_reviews ?? []).filter(
    (pr) =>
      pr.repo_name === objective.repo_name &&
      (pr.state === 'escalated_human' || pr.state === 'pending_review') &&
      inferPRApp(pr) === objective.app_name,
  );
  const appIssues = (factory?.needs_human_issues ?? []).filter(
    (iss) => iss.repo_name === objective.repo_name && inferIssueApp(iss) === objective.app_name,
  );
  const appJobs = (factory?.jobs ?? []).filter(
    (j) =>
      j.repo_name === objective.repo_name &&
      (j.app_name || '') === objective.app_name &&
      (j.status === 'queued' || j.status === 'leased' || j.status === 'running'),
  );
  const appJira = (factory?.jira_tickets ?? []).filter(
    (tk) => tk.repo_name === objective.repo_name && (tk.app_name || '') === objective.app_name,
  );
  const appSessions = dedupeAutomationSessions(factory?.automation_sessions ?? []).filter(
    (s) => s.repo_name === objective.repo_name && (s.app_name || '') === objective.app_name,
  );

  const pct = progressPercent(objective.north_star_current, objective.north_star_target);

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
      {/* Breadcrumb & Product Header */}
      <div className="border-b border-[#e5e3dc] pb-5">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center gap-1.5 text-xs font-medium text-[#57554e] transition hover:text-[#111110]"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          All Products
        </button>

        <div className="mt-3 flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-2xl font-semibold tracking-[-0.02em] text-[#111110]">
                {objective.display_name}
              </h1>
              {audit && (
                <span className={`rounded-full border px-2.5 py-0.5 text-xs font-semibold tabular-nums ${scoreBadgeTone(audit.overall_score)}`}>
                  Health {audit.overall_score}/100
                </span>
              )}
            </div>
            <p className="mt-1.5 max-w-2xl text-sm leading-relaxed text-[#57554e]">{objective.mission}</p>
          </div>

          {!readOnly && (
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction('plan-product', async () => {
                    const r = await api.runObjectivePlanner(objective.repo_name, false, objective.app_name);
                    setProposals(r.proposals);
                    return `Broke down ${objective.display_name}'s goals into ${r.proposals.length} architectural task(s).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-xl border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5 text-[#d9481e]" />
                {busy === 'plan-product' ? 'Planning…' : 'Break Down Goals'}
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction('audit-repo', async () => {
                    await api.runPillarAudits(objective.repo_name, false);
                    return `Refreshed 4-pillar health review for ${objective.display_name}.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-xl border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <ShieldCheck className="h-3.5 w-3.5 text-[#0e6b44]" />
                Refresh Health
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction('open-orca', async () => {
                    const res = await api.orcaHandoff({
                      kind: 'app',
                      repo_name: objective.repo_name,
                      app_name: objective.app_name,
                    });
                    if (!res.ok && res.fallback_deeplink) {
                      window.location.href = res.fallback_deeplink;
                    }
                    return res.message || `Opened ${objective.display_name} in Orca.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-xl bg-[#111110] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
              >
                Continue in Orca
                <ExternalLink className="h-3.5 w-3.5" />
              </button>
            </div>
          )}
        </div>
      </div>

      {notice && (
        <div className="flex items-center justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110]">
          <span>{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* Architectural Goal Breakdown Panel */}
      {proposals.length > 0 && (
        <section className="rounded-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_4px_16px_rgba(17,17,16,0.04)]">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
                <Sparkles className="h-4 w-4 text-[#d9481e]" />
                Architectural Goal Breakdown ({proposals.length})
              </h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                Well-defined tasks aligned to {objective.display_name}&apos;s KPIs and studio gates. Add to backlog or dispatch directly into autonomous build.
              </p>
            </div>
            <button
              type="button"
              onClick={() => setProposals([])}
              className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-xs text-[#57554e]"
            >
              Close
            </button>
          </div>
          <div className="mt-3 divide-y divide-[#efede7]">
            {proposals.map((p, idx) => (
              <div key={idx} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-1 last:pb-0">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold uppercase text-[#57554e]">
                      {p.workstream}
                    </span>
                    <span className="rounded bg-[#fef4e5] px-1.5 py-0.5 text-[10px] font-semibold text-[#9a5504]">
                      {p.predicted_risk} risk
                    </span>
                    <span className="text-xs font-semibold text-[#111110]">{p.title}</span>
                  </div>
                  <p className="mt-0.5 text-[11px] text-[#57554e]">{p.expected_impact}</p>
                </div>
                {p.created ? (
                  <a
                    href={p.github_url || '#'}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 rounded-lg bg-[#e7f4ee] px-2.5 py-1 text-xs font-semibold text-[#0e6b44]"
                  >
                    #{p.github_number}
                    <ExternalLink className="h-3 w-3" />
                  </a>
                ) : !readOnly ? (
                  <div className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        void runAction(`prop-nh-${idx}`, async () => {
                          const r = await api.dispatchPlannerProposal(p, false);
                          setProposals((prev) => prev.map((x, i) => (i === idx ? r.proposal : x)));
                          return `Created backlog issue #${r.proposal.github_number}.`;
                        })
                      }
                      className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                    >
                      Add to Backlog
                    </button>
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        void runAction(`prop-air-${idx}`, async () => {
                          const r = await api.dispatchPlannerProposal(p, true);
                          setProposals((prev) => prev.map((x, i) => (i === idx ? r.proposal : x)));
                          return `Dispatched #${r.proposal.github_number} -> ai-ready${r.job ? ` (${r.job.id})` : ''}.`;
                        })
                      }
                      className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-[11px] font-medium text-white hover:opacity-90"
                    >
                      Build Now
                      <ArrowRight className="h-3 w-3" />
                    </button>
                  </div>
                ) : null}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Goals & 4-Pillar Health Grid */}
      <div className="grid gap-4 lg:grid-cols-12">
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5 lg:col-span-7">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <Target className="h-4 w-4 text-[#d9481e]" />
            North Star &amp; Product Goals
          </h2>

          {objective.north_star_metric && (
            <div className="mt-3.5 rounded-xl bg-[#faf9f6] p-4 ring-1 ring-[#efede7]">
              <div className="flex items-baseline justify-between gap-2">
                <span className="text-xs font-semibold text-[#111110]">
                  {humanizeMetric(objective.north_star_metric)}
                </span>
                <span className="text-sm font-semibold tabular-nums text-[#111110]">
                  {formatMetricValue(objective.north_star_current, objective.north_star_unit)}
                  <span className="font-normal text-[#8a877f]">
                    {' '}
                    / {formatMetricValue(objective.north_star_target, objective.north_star_unit)}
                  </span>
                </span>
              </div>
              <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-[#e5e3dc]">
                <div className="h-full rounded-full bg-[#111110]" style={{ width: `${Math.max(pct, pct > 0 ? 4 : 0)}%` }} />
              </div>
            </div>
          )}

          {objective.kpis.length > 0 && (
            <div className="mt-4 space-y-3">
              {objective.kpis.map((k) => {
                const kPct = progressPercent(k.current, k.target);
                return (
                  <div key={k.id} className="space-y-1">
                    <div className="flex items-center justify-between gap-2 text-xs">
                      <span className="min-w-0 truncate text-[#111110]">
                        {k.label}
                        <span className="ml-1.5 rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-medium text-[#8a877f]">
                          {k.workstream || 'product'}
                        </span>
                      </span>
                      <span className="shrink-0 whitespace-nowrap font-medium tabular-nums text-[#111110]">
                        {formatMetricValue(k.current, k.unit)} → {formatMetricValue(k.target, k.unit)}
                      </span>
                    </div>
                    <div className="h-1 w-full overflow-hidden rounded-full bg-[#efede7]">
                      <div className="h-full rounded-full bg-[#57554e]" style={{ width: `${Math.max(kPct, kPct > 0 ? 4 : 0)}%` }} />
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5 lg:col-span-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <ShieldCheck className="h-4 w-4 text-[#0e6b44]" />
            4-Pillar Product Health
          </h2>
          {audit ? (
            <div className="mt-4 space-y-3.5">
              {[
                { label: 'Performance', score: audit.performance_score, summary: audit.performance_summary },
                { label: 'Security & Auth', score: audit.security_auth_score, summary: audit.security_auth_summary },
                { label: 'Cost & Billing', score: audit.cost_billing_score, summary: audit.cost_billing_summary },
                { label: 'Goal Momentum', score: audit.goal_alignment_score, summary: audit.goal_alignment_summary },
              ].map((p) => (
                <div key={p.label}>
                  <div className="flex items-center justify-between text-xs">
                    <span className="font-medium text-[#111110]">{p.label}</span>
                    <span className={`font-semibold tabular-nums ${scoreTextTone(p.score)}`}>{p.score}/100</span>
                  </div>
                  <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[#efede7]">
                    <div className={`h-full rounded-full ${scoreBarTone(p.score)}`} style={{ width: `${p.score}%` }} />
                  </div>
                  <p className="mt-1 text-[11px] text-[#8a877f]">{p.summary}</p>
                </div>
              ))}
            </div>
          ) : (
            <p className="mt-4 text-xs text-[#57554e]">Run a 4-pillar health review to score this product.</p>
          )}
        </section>
      </div>

      {/* Product Challenges & Gaps */}
      {audit && audit.findings.length > 0 && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <AlertCircle className="h-4 w-4 text-[#d9481e]" />
            Challenges &amp; Backlog Gaps ({audit.findings.length})
          </h2>
          <div className="mt-3 divide-y divide-[#efede7]">
            {audit.findings.map((f) => (
              <div key={f.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-1 last:pb-0">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                      {PILLAR_LABELS[f.pillar] || f.pillar}
                    </span>
                    <span className="text-xs font-semibold text-[#111110]">{f.title}</span>
                  </div>
                  <p className="mt-0.5 text-[11px] text-[#57554e]">{f.detail}</p>
                </div>
                {f.github_issue_number ? (
                  <a
                    href={f.github_issue_url || '#'}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 rounded-lg bg-[#e7f4ee] px-2.5 py-1 text-xs font-semibold text-[#0e6b44]"
                  >
                    Ticket #{f.github_issue_number}
                    <ExternalLink className="h-3 w-3" />
                  </a>
                ) : !readOnly ? (
                  <div className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        void runAction(`pd-nh-${f.id}`, async () => {
                          const r = await api.promoteAuditGap({
                            repo_name: objective.repo_name,
                            app_name: objective.app_name,
                            finding_id: f.id,
                            ai_ready: false,
                          });
                          return r.finding.github_issue_number
                            ? `Added #${r.finding.github_issue_number} to backlog.`
                            : `Added "${f.title}" to backlog.`;
                        })
                      }
                      className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                    >
                      Add to Backlog
                    </button>
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        void runAction(`pd-air-${f.id}`, async () => {
                          const r = await api.promoteAuditGap({
                            repo_name: objective.repo_name,
                            app_name: objective.app_name,
                            finding_id: f.id,
                            ai_ready: true,
                          });
                          return `Queued autonomous build for "${f.title}"${r.job ? ` (${r.job.id})` : ''}.`;
                        })
                      }
                      className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-[11px] font-medium text-white hover:opacity-90"
                    >
                      Build Now
                      <ArrowRight className="h-3 w-3" />
                    </button>
                  </div>
                ) : null}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Open Deliverables, Active Builds & Scoped Backlog */}
      {(appJobs.length > 0 || appPRs.length > 0 || appIssues.length > 0 || appJira.length > 0) && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <GitPullRequest className="h-4 w-4 text-[#d9481e]" />
            Active Builds, Deliverables &amp; Backlog ({appJobs.length + appPRs.length + appIssues.length + appJira.length})
          </h2>
          <div className="mt-3 divide-y divide-[#efede7]">
            {appJobs.map((j) => (
              <div key={j.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold uppercase text-[#0e6b44]">
                      {j.status}
                    </span>
                    <span className="text-xs font-semibold text-[#111110]">
                      {j.github_issue_number ? `#${j.github_issue_number} · ` : ''}{j.title}
                    </span>
                  </div>
                  {j.result_summary && <p className="mt-0.5 text-[11px] text-[#57554e]">{j.result_summary}</p>}
                </div>
              </div>
            ))}
            {appPRs.map((pr) => (
              <div key={pr.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0 flex-1">
                  <div className="text-xs font-semibold text-[#111110]">
                    PR #{pr.pr_number} · {pr.title}
                  </div>
                  <p className="mt-0.5 text-[11px] text-[#57554e]">{tldrSummary(pr.review_summary)}</p>
                </div>
                {!readOnly && (
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      void runAction(`pd-merge-${pr.id}`, async () => {
                        await api.approveAndMergePR(pr.id);
                        return `Approved & merged PR #${pr.pr_number}.`;
                      })
                    }
                    className="rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28]"
                  >
                    Approve &amp; Ship
                  </button>
                )}
              </div>
            ))}
            {appJira.map((tk) => (
              <div key={tk.key} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5">
                    <span className="rounded bg-[#eef4ff] px-1.5 py-0.5 font-mono-code text-[10px] font-semibold text-[#1d4ed8]">
                      Jira {tk.key}
                    </span>
                    <span className="text-xs font-medium text-[#111110]">{tk.title}</span>
                  </div>
                </div>
                {!readOnly && tk.workflow_state === 'needs_human' && (
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      void runAction(`pd-jira-${tk.key}`, async () => {
                        await api.promoteJiraTicketAIReady(tk.key, objective.repo_name, objective.app_name);
                        return `Moved Jira ${tk.key} to autonomous build queue.`;
                      })
                    }
                    className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-[11px] font-medium text-white"
                  >
                    Approve &amp; Build
                    <ArrowRight className="h-3 w-3" />
                  </button>
                )}
              </div>
            ))}
            {appIssues.map((iss) => (
              <div key={iss.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
                <div className="min-w-0 flex-1 text-xs font-medium text-[#111110]">
                  <span className="mr-1.5 font-mono-code text-[11px] text-[#8a877f]">#{iss.github_number}</span>
                  {iss.title}
                </div>
                {!readOnly && iss.github_number > 0 && (
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      void runAction(`pd-iss-${iss.id}`, async () => {
                        const r = await api.approveIssueAIReady(iss.repo_name, iss.github_number);
                        return `Queued autonomous build for #${iss.github_number} (${r.job.id}).`;
                      })
                    }
                    className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-[11px] font-medium text-white"
                  >
                    Approve &amp; Build
                    <ArrowRight className="h-3 w-3" />
                  </button>
                )}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* Product Context Sessions */}
      {appSessions.length > 0 && (
        <AutomationSessionList
          sessions={appSessions}
          title={`${objective.display_name} Context Sessions`}
          subtitle="Review what the autonomous fleet built, checked, and delivered for this product."
          showFilters={false}
          readOnly={readOnly}
          onRefresh={onRefresh}
          onNotice={setNotice}
        />
      )}

      {/* Quiet Collapsible Technical Details (hides YAML/SLO plumbing until needed!) */}
      <div className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-4 py-3">
        <button
          type="button"
          onClick={() => setShowTech((v) => !v)}
          className="flex w-full items-center justify-between text-left text-xs font-medium text-[#57554e] hover:text-[#111110]"
        >
          <span className="inline-flex items-center gap-1.5">
            <Sparkles className="h-3.5 w-3.5 text-[#8a877f]" />
            Workspace &amp; SLO Guardrail Details
          </span>
          {showTech ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
        </button>
        {showTech && (
          <div className="mt-3 grid gap-2 border-t border-[#e5e3dc] pt-3 font-mono-code text-[11px] text-[#57554e] sm:grid-cols-2">
            <div>Repo: {objective.repo_name}</div>
            <div>Manifest: {objective.manifest_path}</div>
            <div>SLO p95 ≤ {objective.slo_guardrails.p95_latency_ms}ms · error ≤ {objective.slo_guardrails.error_rate_max_pct}%</div>
            <div>Spend cap: ${objective.slo_guardrails.monthly_spend_cap_usd}/mo · service: {objective.observability.gcp_service || objective.app_name}</div>
          </div>
        )}
      </div>
    </div>
  );
}
