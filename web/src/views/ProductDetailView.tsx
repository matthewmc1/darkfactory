import {
  Activity,
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  GitPullRequest,
  ListChecks,
  Plus,
  ShieldCheck,
  Sparkles,
  Target,
  Ticket,
  TrendingDown,
  TrendingUp,
  Zap,
} from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { api } from '../api';
import { ActiveBuildCard } from '../components/ActiveBuildInspector';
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
import type {
  AppObjective,
  AuditFinding,
  FactoryStatusResponse,
  PlannedTicketProposal,
  ProductUsageEvolution,
  UsageMetricTrend,
} from '../types';

function MiniSparkline({ values, trend }: { values: number[]; trend: string }) {
  if (values.length < 2) return null;
  const w = 52;
  const h = 16;
  const min = Math.min(...values);
  const max = Math.max(...values);
  const span = max - min || 1;
  const pts = values
    .map((v, i) => {
      const x = (i / (values.length - 1)) * (w - 4) + 2;
      const y = h - 2 - ((v - min) / span) * (h - 4);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');
  const stroke =
    trend === 'improving' || trend === 'on_target'
      ? '#0e6b44'
      : trend === 'regressing'
        ? '#b42318'
        : '#8a877f';
  return (
    <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} className="shrink-0" aria-hidden="true">
      <polyline fill="none" stroke={stroke} strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" points={pts} />
    </svg>
  );
}

function trendPillTone(trend: string): string {
  switch (trend) {
    case 'improving':
    case 'on_target':
      return 'bg-[#e7f4ee] text-[#0e6b44]';
    case 'regressing':
      return 'bg-[#fdeceb] text-[#b42318]';
    case 'uninstrumented':
      return 'bg-[#f4f3ee] text-[#57554e]';
    default:
      return 'bg-[#fef4e5] text-[#9a5504]';
  }
}

function patternBadgeMeta(kind?: string): { label: string; cls: string } {
  switch (kind) {
    case 'growth_outreach':
      return { label: 'Outreach & Marketing', cls: 'bg-[#f3e8ff] text-[#6b21a8]' };
    case 'launch_video':
      return { label: 'YouTube & Demo', cls: 'bg-[#ffe8e6] text-[#b42318]' };
    case 'seo_distribution':
      return { label: 'SEO & Social', cls: 'bg-[#f3e8ff] text-[#6b21a8]' };
    case 'tool_known_gap':
      return { label: 'Tool Gap', cls: 'bg-[#fef4e5] text-[#9a5504]' };
    case 'dead_code_bloat':
      return { label: 'Prune Dead Code', cls: 'bg-[#fef2f2] text-[#991b1b]' };
    case 'surface_complexity':
    case 'pre_pmf_focus':
      return { label: 'Simplify UX', cls: 'bg-[#fff7ed] text-[#9a3412]' };
    case 'regression':
      return { label: 'Regression Alert', cls: 'bg-[#fdeceb] text-[#b42318]' };
    case 'operator_observation':
      return { label: 'Observed Shift', cls: 'bg-[#fef4e5] text-[#9a5504]' };
    case 'emerging_traction':
      return { label: 'Emerging Traction ↑', cls: 'bg-[#e7f4ee] text-[#0e6b44]' };
    case 'instrumentation_gap':
      return { label: 'Telemetry Blind Spot', cls: 'bg-[#eef4ff] text-[#1d4ed8]' };
    case 'retention_decay':
      return { label: 'Retention Loop', cls: 'bg-[#fef4e5] text-[#9a5504]' };
    case 'conversion_friction':
      return { label: 'Conversion Friction', cls: 'bg-[#fef4e5] text-[#9a5504]' };
    default:
      return { label: 'Activation / Value', cls: 'bg-[#f4f3ee] text-[#57554e]' };
  }
}

function evolutionActionBadge(action?: string): { label: string; cls: string } | null {
  switch (action) {
    case 'distribute':
      return { label: 'Distribute', cls: 'bg-[#f3e8ff] text-[#6b21a8]' };
    case 'add':
      return { label: 'Add', cls: 'bg-[#e7f4ee] text-[#0e6b44]' };
    case 'improve':
      return { label: 'Improve', cls: 'bg-[#eef4ff] text-[#1d4ed8]' };
    case 'simplify':
      return { label: 'Simplify', cls: 'bg-[#fff7ed] text-[#9a3412]' };
    case 'remove':
      return { label: 'Remove', cls: 'bg-[#fdeceb] text-[#b42318]' };
    default:
      return null;
  }
}

interface Props {
  objective: AppObjective;
  factory: FactoryStatusResponse | null;
  initialPillar?: string;
  readOnly: boolean;
  onBack: () => void;
  onRefresh: () => void;
}

export function ProductDetailView({ objective, factory, initialPillar = '', readOnly, onBack, onRefresh }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showTech, setShowTech] = useState(false);
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);
  const [trackFilter, setTrackFilter] = useState<string>('');
  const [pillarFilter, setPillarFilter] = useState<string>(initialPillar);
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [evolution, setEvolution] = useState<ProductUsageEvolution | null>(null);
  const [showSignalForm, setShowSignalForm] = useState(false);
  const [sigMetricId, setSigMetricId] = useState(objective.north_star_metric || objective.kpis[0]?.id || 'custom_signal');
  const [sigValue, setSigValue] = useState('');
  const [sigSource, setSigSource] = useState('operator');
  const [sigNote, setSigNote] = useState('');
  const [propAIReady, setPropAIReady] = useState<Record<string, boolean>>({});

  useEffect(() => {
    setPillarFilter(initialPillar);
  }, [initialPillar, objective.id]);

  const loadEvolution = useCallback(async () => {
    try {
      const r = await api.getProductUsageEvolution(objective.repo_name, objective.app_name);
      setEvolution(r.evolution);
    } catch {
      // Non-fatal if endpoint unavailable in offline/mocked tests.
    }
  }, [objective.repo_name, objective.app_name]);

  useEffect(() => {
    void loadEvolution();
  }, [loadEvolution, objective.updated_at]);

  const trendByMetric = new Map<string, UsageMetricTrend>();
  for (const tr of evolution?.metric_trends ?? []) {
    trendByMetric.set(tr.metric_id, tr);
  }
  const activeProposals = proposals.length > 0 ? proposals : evolution?.proposals ?? [];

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
                      focus_pillar: pillarFilter || undefined,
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
        <div
          role={notice.startsWith('Error:') ? 'alert' : 'status'}
          className={`sticky top-3 z-30 flex items-center justify-between gap-3 rounded-xl border px-4 py-2.5 text-xs shadow-[0_6px_20px_rgba(17,17,16,0.08)] ${
            notice.startsWith('Error:')
              ? 'border-[#f4b4ae] bg-[#fdeceb] text-[#b42318]'
              : 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
          }`}
        >
          <span className="font-medium">{notice}</span>
          <button
            type="button"
            onClick={() => setNotice(null)}
            className="shrink-0 font-semibold opacity-75 hover:opacity-100"
          >
            Dismiss
          </button>
        </div>
      )}

      {/* Goals & 4-Pillar Health Grid */}
      <div className="grid gap-4 lg:grid-cols-12">
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5 lg:col-span-7">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Target className="h-4 w-4 text-[#d9481e]" />
              North Star &amp; Product Goals
            </h2>
            {!readOnly && (
              <button
                type="button"
                onClick={() => {
                  setShowSignalForm((v) => !v);
                  if (!sigMetricId) setSigMetricId(objective.north_star_metric || objective.kpis[0]?.id || 'usage_signal');
                }}
                className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
              >
                <Plus className="h-3 w-3 text-[#d9481e]" />
                Log Usage Signal
              </button>
            )}
          </div>

          {showSignalForm && !readOnly && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                const parsed = Number.parseFloat(sigValue);
                if (Number.isNaN(parsed)) {
                  setNotice('Error: enter a numeric metric value (e.g. 12.5).');
                  return;
                }
                void runAction('record-signal', async () => {
                  const r = await api.recordUsageSignal({
                    repo_name: objective.repo_name,
                    app_name: objective.app_name,
                    metric_id: sigMetricId,
                    value: parsed,
                    source: sigSource,
                    note: sigNote.trim() || undefined,
                  });
                  setEvolution(r.evolution);
                  setProposals(r.evolution.proposals);
                  setSigValue('');
                  setSigNote('');
                  setShowSignalForm(false);
                  return `Logged ${sigMetricId} = ${parsed} and updated usage evolution & phased task breakdown.`;
                });
              }}
              className="mt-3 space-y-2.5 rounded-xl border border-[#d4d1c7] bg-[#faf9f6] p-3.5"
            >
              <div className="text-[11px] font-semibold text-[#111110]">
                Record Live Usage Reading or Observed Behavior Shift
              </div>
              <div className="grid gap-2 sm:grid-cols-3">
                <select
                  value={sigMetricId}
                  onChange={(e) => setSigMetricId(e.target.value)}
                  className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
                >
                  {objective.north_star_metric && (
                    <option value={objective.north_star_metric}>
                      North Star: {humanizeMetric(objective.north_star_metric)}
                    </option>
                  )}
                  {objective.kpis.map((k) => (
                    <option key={k.id} value={k.id}>
                      KPI: {k.label}
                    </option>
                  ))}
                </select>
                <input
                  type="number"
                  step="any"
                  required
                  value={sigValue}
                  onChange={(e) => setSigValue(e.target.value)}
                  placeholder="Observed value (e.g. 14.5)"
                  className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
                />
                <select
                  value={sigSource}
                  onChange={(e) => setSigSource(e.target.value)}
                  className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
                >
                  <option value="operator">Operator Observation</option>
                  <option value="posthog">PostHog Funnel</option>
                  <option value="bigquery">BigQuery Cohort</option>
                </select>
              </div>
              <input
                type="text"
                value={sigNote}
                onChange={(e) => setSigNote(e.target.value)}
                placeholder="Optional usage pattern note (e.g. Mobile users drop off on step 2 / returning users share cards 3x)"
                className="w-full rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#111110]"
              />
              <div className="flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setShowSignalForm(false)}
                  className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] text-[#57554e]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busy !== null}
                  className="inline-flex items-center gap-1 rounded-lg bg-[#111110] px-3 py-1 text-[11px] font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
                >
                  {busy === 'record-signal' ? 'Saving…' : 'Save & Re-Plan'}
                </button>
              </div>
            </form>
          )}

          {objective.north_star_metric && (() => {
            const nsTrend = trendByMetric.get(objective.north_star_metric);
            return (
              <div className="mt-3.5 rounded-xl bg-[#faf9f6] p-4 ring-1 ring-[#efede7]">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-xs font-semibold text-[#111110]">
                      {humanizeMetric(objective.north_star_metric)}
                    </span>
                    {nsTrend && (
                      <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${trendPillTone(nsTrend.trend)}`}>
                        {nsTrend.delta_text}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-2">
                    {nsTrend && <MiniSparkline values={nsTrend.history} trend={nsTrend.trend} />}
                    <span className="text-sm font-semibold tabular-nums text-[#111110]">
                      {formatMetricValue(objective.north_star_current, objective.north_star_unit)}
                      <span className="font-normal text-[#8a877f]">
                        {' '}
                        / {formatMetricValue(objective.north_star_target, objective.north_star_unit)}
                      </span>
                    </span>
                  </div>
                </div>
                <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-[#e5e3dc]">
                  <div className="h-full rounded-full bg-[#111110]" style={{ width: `${Math.max(pct, pct > 0 ? 4 : 0)}%` }} />
                </div>
                {nsTrend?.funnel_events && nsTrend.funnel_events.length > 0 && (
                  <div className="mt-2 font-mono-code text-[10px] text-[#8a877f]">
                    Funnel: {nsTrend.funnel_events.join(' → ')}
                  </div>
                )}
              </div>
            );
          })()}

          {objective.kpis.length > 0 && (
            <div className="mt-4 space-y-3">
              {objective.kpis.map((k) => {
                const kPct = progressPercent(k.current, k.target);
                const tr = trendByMetric.get(k.id);
                return (
                  <div key={k.id} className="space-y-1">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                      <span className="flex min-w-0 flex-wrap items-center gap-1.5 text-[#111110]">
                        <span className="truncate">{k.label}</span>
                        <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-medium text-[#8a877f]">
                          {k.workstream || 'product'}
                        </span>
                        {tr && (
                          <span className={`rounded-full px-1.5 py-0.5 text-[9px] font-semibold ${trendPillTone(tr.trend)}`}>
                            {tr.delta_text}
                          </span>
                        )}
                      </span>
                      <span className="flex shrink-0 items-center gap-2 whitespace-nowrap font-medium tabular-nums text-[#111110]">
                        {tr && <MiniSparkline values={tr.history} trend={tr.trend} />}
                        {formatMetricValue(k.current, k.unit)} → {formatMetricValue(k.target, k.unit)}
                      </span>
                    </div>
                    <div className="h-1 w-full overflow-hidden rounded-full bg-[#efede7]">
                      <div className="h-full rounded-full bg-[#57554e]" style={{ width: `${Math.max(kPct, kPct > 0 ? 4 : 0)}%` }} />
                    </div>
                    {tr?.funnel_events && tr.funnel_events.length > 0 && (
                      <div className="font-mono-code text-[10px] text-[#8a877f]">
                        Events: {tr.funnel_events.join(' → ')}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </section>

        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5 lg:col-span-5">
          <div className="flex items-center justify-between gap-2">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <ShieldCheck className="h-4 w-4 text-[#0e6b44]" />
              4-Pillar Product Health
            </h2>
            <span className="text-[10px] text-[#8a877f]">Click pillar to filter reviews</span>
          </div>
          {audit ? (
            <div className="mt-3.5 space-y-2.5">
              {[
                { key: 'performance', label: 'Performance', score: audit.performance_score, summary: audit.performance_summary },
                { key: 'security_auth', label: 'Security & Auth', score: audit.security_auth_score, summary: audit.security_auth_summary },
                { key: 'cost_billing', label: 'Cost & Billing', score: audit.cost_billing_score, summary: audit.cost_billing_summary },
                { key: 'backlog_gap', label: 'Goal Momentum', score: audit.goal_alignment_score, summary: audit.goal_alignment_summary },
              ].map((p) => {
                const selected = pillarFilter === p.key;
                const count = audit.findings.filter((f) => f.pillar === p.key).length;
                return (
                  <button
                    key={p.key}
                    type="button"
                    onClick={() => setPillarFilter((cur) => (cur === p.key ? '' : p.key))}
                    className={`w-full rounded-xl border p-2.5 text-left transition ${
                      selected
                        ? 'border-[#111110] bg-[#faf9f6]'
                        : 'border-transparent hover:border-[#e5e3dc] hover:bg-[#faf9f6]/70'
                    }`}
                  >
                    <div className="flex items-center justify-between text-xs">
                      <span className="flex items-center gap-1.5 font-medium text-[#111110]">
                        {p.label}
                        {count > 0 && (
                          <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[9px] font-semibold text-[#57554e]">
                            {count} rec{count === 1 ? '' : 's'}
                          </span>
                        )}
                      </span>
                      <span className={`font-semibold tabular-nums ${scoreTextTone(p.score)}`}>{p.score}/100</span>
                    </div>
                    <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[#efede7]">
                      <div className={`h-full rounded-full ${scoreBarTone(p.score)}`} style={{ width: `${p.score}%` }} />
                    </div>
                    <p className="mt-1 text-[11px] text-[#8a877f]">{p.summary}</p>
                  </button>
                );
              })}
            </div>
          ) : (
            <p className="mt-4 text-xs text-[#57554e]">Run a 4-pillar health review to score this product.</p>
          )}
        </section>
      </div>

      {/* Evolving Usage Patterns, Tool Evaluation & Multi-Track Product Breakdown */}
      {(evolution || activeProposals.length > 0) && (
        <section className="rounded-2xl border border-[#d4d1c7] bg-white p-5 shadow-[0_4px_16px_rgba(17,17,16,0.03)]">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
                <Activity className="h-4 w-4 text-[#d9481e]" />
                Product Evolution, Growth &amp; Task Breakdown ({activeProposals.length})
              </h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                {evolution?.summary || `Multi-track breakdown covering outreach/marketing, YouTube/demo launch, tool capability gaps, and pruning bloat.`}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {evolution && evolution.improving_metrics_count > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full bg-[#e7f4ee] px-2.5 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                  <TrendingUp className="h-3 w-3" />
                  {evolution.improving_metrics_count} traction
                </span>
              )}
              {evolution && evolution.regressing_count > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full bg-[#fdeceb] px-2.5 py-0.5 text-[10px] font-semibold text-[#b42318]">
                  <TrendingDown className="h-3 w-3" />
                  {evolution.regressing_count} regressing
                </span>
              )}
              {!readOnly && (
                <button
                  type="button"
                  disabled={busy !== null}
                  onClick={() =>
                    void runAction('plan-refresh', async () => {
                      const r = await api.runObjectivePlanner(objective.repo_name, false, objective.app_name);
                      setProposals(r.proposals);
                      await loadEvolution();
                      return `Evaluated ${objective.display_name} into ${r.proposals.length} growth, product & pruning task(s).`;
                    })
                  }
                  className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                >
                  <Sparkles className="h-3 w-3 text-[#d9481e]" />
                  {busy === 'plan-refresh' ? 'Analyzing…' : 'Re-Evaluate Product'}
                </button>
              )}
            </div>
          </div>

          {/* Codebase & Distribution Readiness Snapshot */}
          {evolution?.tool_audit && (
            <div className="mt-3 flex flex-wrap items-center gap-1.5 rounded-xl border border-[#efede7] bg-[#faf9f6] px-3 py-2 text-[11px] text-[#57554e]">
              <span className="font-semibold text-[#111110]">Tool Surface:</span>
              <span className="rounded bg-white px-1.5 py-0.5 font-mono-code text-[10px] ring-1 ring-[#e5e3dc]">
                {evolution.tool_audit.framework}
              </span>
              <span>
                {evolution.tool_audit.route_count} routes · {evolution.tool_audit.component_count} components · {evolution.tool_audit.test_file_count} tests
              </span>
              <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${evolution.tool_audit.has_growth_playbook ? 'bg-[#e7f4ee] text-[#0e6b44]' : 'bg-[#f3e8ff] text-[#6b21a8]'}`}>
                Outreach Kit: {evolution.tool_audit.has_growth_playbook ? 'Ready' : 'Needed'}
              </span>
              <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${evolution.tool_audit.has_demo_or_video ? 'bg-[#e7f4ee] text-[#0e6b44]' : 'bg-[#ffe8e6] text-[#b42318]'}`}>
                YouTube / Demo: {evolution.tool_audit.has_demo_or_video ? 'Present' : 'Missing'}
              </span>
              {((evolution.tool_audit.unused_modules?.length ?? 0) + (evolution.tool_audit.unused_dependencies?.length ?? 0)) > 0 && (
                <span className="rounded-full bg-[#fef2f2] px-2 py-0.5 text-[10px] font-semibold text-[#991b1b]">
                  {(evolution.tool_audit.unused_modules?.length ?? 0) + (evolution.tool_audit.unused_dependencies?.length ?? 0)} prune candidate(s)
                </span>
              )}
              {(evolution.tool_audit.oversized_files?.length ?? 0) > 0 && (
                <span className="rounded-full bg-[#fff7ed] px-2 py-0.5 text-[10px] font-semibold text-[#9a3412]">
                  {evolution.tool_audit.oversized_files!.length} oversized file(s)
                </span>
              )}
            </div>
          )}

          {/* Track Filter Pills (Growth/Outreach, Product/UX, Simplify/Prune, Ops) */}
          {activeProposals.length > 0 && (
            <div className="mt-3 flex flex-wrap items-center gap-1.5">
              {(
                [
                  ['', 'All Tracks', activeProposals.length],
                  ['growth_marketing', 'Growth & Outreach', activeProposals.filter((x) => x.category === 'growth_marketing').length],
                  ['product_improve', 'Product & UX', activeProposals.filter((x) => x.category === 'product_improve' || !x.category).length],
                  ['product_prune', 'Simplify & Prune', activeProposals.filter((x) => x.category === 'product_prune').length],
                  ['engineering_ops', 'Reliability & Ops', activeProposals.filter((x) => x.category === 'engineering_ops').length],
                ] as const
              )
                .filter(([key, , count]) => key === '' || count > 0)
                .map(([key, label, count]) => (
                  <button
                    key={key || 'all'}
                    type="button"
                    onClick={() => setTrackFilter(key)}
                    className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition ${
                      trackFilter === key
                        ? 'bg-[#111110] text-white'
                        : 'border border-[#e5e3dc] bg-[#faf9f6] text-[#57554e] hover:border-[#111110] hover:text-[#111110]'
                    }`}
                  >
                    {label}
                    <span className={`tabular-nums text-[10px] ${trackFilter === key ? 'text-[#d4d1c7]' : 'text-[#8a877f]'}`}>
                      {count}
                    </span>
                  </button>
                ))}
            </div>
          )}

          {/* Detected Evolving Usage Patterns Strip */}
          {evolution && evolution.patterns.length > 0 && (
            <div className="mt-3.5 grid gap-2 sm:grid-cols-2">
              {evolution.patterns.slice(0, 4).map((pat) => {
                const badge = patternBadgeMeta(pat.kind);
                return (
                  <div key={pat.id} className="rounded-xl border border-[#efede7] bg-[#faf9f6] p-3">
                    <div className="flex flex-wrap items-center justify-between gap-1.5">
                      <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${badge.cls}`}>
                        {badge.label}
                      </span>
                      <span className="font-mono-code text-[10px] text-[#8a877f]">{pat.trend_label}</span>
                    </div>
                    <div className="mt-1.5 text-xs font-semibold text-[#111110]">{pat.title}</div>
                    <p className="mt-0.5 text-[11px] leading-relaxed text-[#57554e]">{pat.summary}</p>
                    {pat.funnel_events && pat.funnel_events.length > 0 && (
                      <div className="mt-1.5 font-mono-code text-[10px] text-[#8a877f]">
                        {pat.funnel_events.join(' → ')}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* Multi-Track Objective Task Breakdown List */}
          {activeProposals.length > 0 && (
            <div className="mt-4 space-y-2.5">
              {activeProposals
                .filter((p) => !trackFilter || (p.category || 'product_improve') === trackFilter)
                .map((p) => {
                const badge = patternBadgeMeta(p.pattern_kind);
                const actionBadge = evolutionActionBadge(p.evolution_action);
                const propKey = p.title;
                const stepKey = `prop-steps-${propKey}`;
                const stepsOpen = Boolean(expandedSteps[stepKey]);
                const hasSteps = (p.action_steps?.length ?? 0) > 0;
                const isAIReady = Boolean(propAIReady[propKey]) || (p.labels ?? []).includes('ai-ready');
                return (
                  <article key={propKey} className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 p-3.5">
                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                      <div className="min-w-0 flex-1 space-y-1.5">
                        <div className="flex flex-wrap items-center gap-1.5">
                          {p.phase && (
                            <span className="rounded-md bg-[#111110] px-2 py-0.5 text-[10px] font-semibold text-white">
                              {p.phase}
                            </span>
                          )}
                          <span className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${badge.cls}`}>
                            {badge.label}
                          </span>
                          {actionBadge && (
                            <span className={`rounded-md px-1.5 py-0.5 text-[10px] font-semibold uppercase ${actionBadge.cls}`}>
                              {actionBadge.label}
                            </span>
                          )}
                          {p.execution_mode === 'co_pilot' && (
                            <span className="rounded-md bg-white px-1.5 py-0.5 text-[10px] font-semibold text-[#6b21a8] ring-1 ring-[#e9d5ff]">
                              Co-Pilot Kit
                            </span>
                          )}
                          <span className="rounded bg-white px-1.5 py-0.5 text-[10px] font-semibold uppercase text-[#57554e] ring-1 ring-[#e5e3dc]">
                            {p.workstream}
                          </span>
                          {p.trend_label && (
                            <span className="font-mono-code text-[10px] text-[#8a877f]">{p.trend_label}</span>
                          )}
                          {p.created && p.github_number ? (
                            <a
                              href={p.github_url || `https://github.com/${p.repo_name}/issues/${p.github_number}`}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex items-center gap-1 font-mono-code text-[11px] font-semibold text-[#111110] underline decoration-[#d4d1c7] underline-offset-2 hover:text-[#d9481e]"
                            >
                              GH #{p.github_number}
                              <ExternalLink className="h-2.5 w-2.5" />
                            </a>
                          ) : null}
                        </div>

                        <div className="text-xs font-semibold text-[#111110]">{p.title}</div>

                        {p.value_hypothesis ? (
                          <div className="rounded-lg border border-[#efede7] bg-white px-3 py-2 text-[11px] leading-relaxed text-[#111110]">
                            <span className="font-semibold text-[#0e6b44]">Value Hypothesis: </span>
                            {p.value_hypothesis}
                          </div>
                        ) : (
                          <p className="text-[11px] text-[#57554e]">{p.expected_impact}</p>
                        )}

                        {p.evidence && (
                          <div className="font-mono-code text-[10px] text-[#57554e]">
                            Evidence: {p.evidence}
                          </div>
                        )}

                        {p.funnel_events && p.funnel_events.length > 0 && (
                          <div className="font-mono-code text-[10px] text-[#8a877f]">
                            Funnel: {p.funnel_events.join(' → ')}
                          </div>
                        )}

                        {hasSteps && (
                          <div>
                            <button
                              type="button"
                              onClick={() => setExpandedSteps((prev) => ({ ...prev, [stepKey]: !prev[stepKey] }))}
                              className="inline-flex items-center gap-1 text-[11px] font-medium text-[#57554e] hover:text-[#111110]"
                            >
                              <ListChecks className="h-3 w-3" />
                              {stepsOpen ? 'Hide breakdown steps' : `View ${p.action_steps!.length} execution steps`}
                              {stepsOpen ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                            </button>
                            {stepsOpen && (
                              <ol className="mt-1.5 list-decimal space-y-1 pl-4 text-[11px] text-[#57554e]">
                                {p.action_steps!.map((st, sIdx) => (
                                  <li key={sIdx}>{st}</li>
                                ))}
                              </ol>
                            )}
                          </div>
                        )}
                      </div>

                      {!readOnly && (
                        <div className="flex shrink-0 flex-row flex-wrap items-center gap-1.5 sm:flex-col sm:items-stretch">
                          {p.created && isAIReady ? (
                            <span className="inline-flex items-center justify-center gap-1 rounded-lg bg-[#e7f4ee] px-3 py-1.5 text-[11px] font-semibold text-[#0e6b44]">
                              <CheckCircle2 className="h-3 w-3" />
                              Queued · ai-ready
                            </span>
                          ) : p.created && p.github_number ? (
                            <button
                              type="button"
                              disabled={busy !== null}
                              onClick={() =>
                                void runAction(`prop-promote-${propKey}`, async () => {
                                  const r = await api.approveIssueAIReady(p.repo_name, p.github_number!);
                                  setPropAIReady((prev) => ({ ...prev, [propKey]: true }));
                                  return `Marked #${p.github_number} ai-ready & queued worker job (${r.job.id}).`;
                                })
                              }
                              className="inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-lg bg-[#0e6b44] px-3 py-1.5 text-[11px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                            >
                              <Zap className="h-3 w-3" />
                              {busy === `prop-promote-${propKey}` ? 'Dispatching…' : 'Mark ai-ready & Pick Up'}
                            </button>
                          ) : (
                            <>
                              <button
                                type="button"
                                disabled={busy !== null}
                                onClick={() =>
                                  void runAction(`prop-nh-${propKey}`, async () => {
                                    const r = await api.dispatchPlannerProposal(p, false);
                                    const baseList = proposals.length > 0 ? proposals : activeProposals;
                                    setProposals(baseList.map((x) => (x.title === propKey ? r.proposal : x)));
                                    return `Created GitHub issue #${r.proposal.github_number} (needs-human).`;
                                  })
                                }
                                className="inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-white px-3 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                              >
                                <Ticket className="h-3 w-3 text-[#57554e]" />
                                {busy === `prop-nh-${propKey}` ? 'Creating…' : 'Create GH Issue'}
                              </button>
                              <button
                                type="button"
                                disabled={busy !== null}
                                onClick={() =>
                                  void runAction(`prop-air-${propKey}`, async () => {
                                    const r = await api.dispatchPlannerProposal(p, true);
                                    const baseList = proposals.length > 0 ? proposals : activeProposals;
                                    setProposals(baseList.map((x) => (x.title === propKey ? r.proposal : x)));
                                    setPropAIReady((prev) => ({ ...prev, [propKey]: true }));
                                    return `Created GH #${r.proposal.github_number || ''} as ai-ready & queued build${r.job ? ` (${r.job.id})` : ''}.`;
                                  })
                                }
                                className="inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-lg bg-[#0e6b44] px-3 py-1.5 text-[11px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                              >
                                <Zap className="h-3 w-3" />
                                {busy === `prop-air-${propKey}` ? 'Dispatching…' : 'Pick Up Now (ai-ready)'}
                              </button>
                            </>
                          )}
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              void runAction(`prop-orca-${propKey}`, async () => {
                                const res = await api.orcaHandoff({
                                  kind: p.created && p.github_number ? 'issue' : 'proposal',
                                  repo_name: objective.repo_name,
                                  app_name: objective.app_name,
                                  issue_number: p.created ? p.github_number : undefined,
                                  proposal_title: p.title,
                                  proposal_context: p.body_markdown || p.value_hypothesis || p.expected_impact,
                                });
                                if (!res.ok && res.fallback_deeplink) {
                                  window.location.href = res.fallback_deeplink;
                                }
                                return res.message || `Opened "${p.title}" in ${objective.display_name}'s Orca workspace.`;
                              })
                            }
                            className="inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                          >
                            Open in Orca
                            <ExternalLink className="h-2.5 w-2.5" />
                          </button>
                        </div>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>
      )}

      {/* Actionable Product Audit Reviews (Performance, Security, Cost & Goals -> GH Ticket -> ai-ready Pickup) */}
      {audit && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
                <AlertCircle className="h-4 w-4 text-[#d9481e]" />
                Actionable Audit Reviews ({audit.findings.length})
              </h2>
              <p className="mt-0.5 text-xs text-[#57554e]">
                Concrete recommendations from codebase, SLO, security, and cost audits. Create a GitHub issue for review or pick it up immediately as <code className="rounded bg-[#f4f3ee] px-1 text-[11px]">ai-ready</code>.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  ['', 'All', audit.findings.length],
                  ['performance', 'Performance', audit.findings.filter((f) => f.pillar === 'performance').length],
                  ['security_auth', 'Security', audit.findings.filter((f) => f.pillar === 'security_auth').length],
                  ['cost_billing', 'Cost', audit.findings.filter((f) => f.pillar === 'cost_billing').length],
                  ['backlog_gap', 'Goals', audit.findings.filter((f) => f.pillar === 'backlog_gap').length],
                ] as const
              ).map(([key, label, count]) => (
                <button
                  key={key || 'all'}
                  type="button"
                  onClick={() => setPillarFilter(key)}
                  className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition ${
                    pillarFilter === key
                      ? 'bg-[#111110] text-white'
                      : 'border border-[#e5e3dc] bg-[#faf9f6] text-[#57554e] hover:border-[#111110] hover:text-[#111110]'
                  }`}
                >
                  {label}
                  <span className={`tabular-nums text-[10px] ${pillarFilter === key ? 'text-[#d4d1c7]' : 'text-[#8a877f]'}`}>
                    {count}
                  </span>
                </button>
              ))}
            </div>
          </div>

          {(() => {
            const visibleFindings = audit.findings.filter((f) => !pillarFilter || f.pillar === pillarFilter);
            if (visibleFindings.length === 0) {
              return (
                <div className="mt-4 flex items-center gap-2 rounded-xl border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
                  <CheckCircle2 className="h-4 w-4 text-[#0e6b44]" />
                  No open recommendations in this pillar for {objective.display_name}. Click <strong>Refresh Health</strong> above to re-scan the codebase.
                </div>
              );
            }

            const resolveState = (f: AuditFinding) => {
              if (f.workflow_state) return f.workflow_state;
              if (f.github_issue_number) {
                const matchedJob = (factory?.jobs ?? []).find(
                  (j) =>
                    j.repo_name === objective.repo_name &&
                    j.github_issue_number === f.github_issue_number &&
                    (j.status === 'queued' || j.status === 'leased' || j.status === 'running'),
                );
                if (matchedJob) return matchedJob.status === 'queued' ? 'ai_ready' : 'building';
                const matchedAI = (factory?.ai_ready_issues ?? []).some(
                  (iss) => iss.repo_name === objective.repo_name && iss.github_number === f.github_issue_number,
                );
                if (matchedAI) return 'ai_ready';
                return 'needs_human';
              }
              return 'open';
            };

            return (
              <div className="mt-4 space-y-3">
                {visibleFindings.map((f) => {
                  const wfState = resolveState(f);
                  const stepsOpen = Boolean(expandedSteps[f.id]);
                  const hasSteps = (f.action_steps?.length ?? 0) > 0;
                  return (
                    <article key={f.id} className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 p-4">
                      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                        <div className="min-w-0 flex-1 space-y-2">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="rounded-md bg-white px-2 py-0.5 text-[10px] font-semibold text-[#111110] ring-1 ring-[#e5e3dc]">
                              {PILLAR_LABELS[f.pillar] || f.pillar}
                            </span>
                            <span
                              className={`rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase ${
                                f.severity === 'high' || f.severity === 'critical'
                                  ? 'bg-[#fdeceb] text-[#b42318]'
                                  : f.severity === 'medium'
                                    ? 'bg-[#fef4e5] text-[#9a5504]'
                                    : 'bg-[#f4f3ee] text-[#57554e]'
                              }`}
                            >
                              {f.severity}
                            </span>
                            {wfState === 'building' && (
                              <span className="inline-flex items-center gap-1 rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                                <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-[#0e6b44]" />
                                Building Now
                              </span>
                            )}
                            {wfState === 'ai_ready' && (
                              <span className="rounded-full bg-[#eef4ff] px-2 py-0.5 text-[10px] font-semibold text-[#1d4ed8]">
                                Queued · ai-ready
                              </span>
                            )}
                            {wfState === 'needs_human' && (
                              <span className="rounded-full bg-[#fef4e5] px-2 py-0.5 text-[10px] font-semibold text-[#9a5504]">
                                GH Issue · needs-human
                              </span>
                            )}
                            {wfState === 'delivered' && (
                              <span className="rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                                Shipped
                              </span>
                            )}
                            {f.github_issue_number ? (
                              <a
                                href={f.github_issue_url || `https://github.com/${objective.repo_name}/issues/${f.github_issue_number}`}
                                target="_blank"
                                rel="noreferrer"
                                className="inline-flex items-center gap-1 font-mono-code text-[11px] font-semibold text-[#111110] underline decoration-[#d4d1c7] underline-offset-2 hover:text-[#d9481e]"
                              >
                                #{f.github_issue_number}
                                <ExternalLink className="h-2.5 w-2.5" />
                              </a>
                            ) : null}
                          </div>

                          <h3 className="text-xs font-semibold text-[#111110]">{f.title}</h3>

                          {f.recommendation ? (
                            <div className="rounded-lg border border-[#efede7] bg-white px-3 py-2 text-[11px] leading-relaxed text-[#111110]">
                              <span className="font-semibold text-[#0e6b44]">Recommendation: </span>
                              {f.recommendation}
                            </div>
                          ) : (
                            <p className="text-[11px] text-[#57554e]">{f.detail}</p>
                          )}

                          {(f.evidence || f.expected_impact) && (
                            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px]">
                              {f.evidence && (
                                <span className="font-mono-code text-[10px] text-[#57554e]">
                                  Evidence: {f.evidence}
                                </span>
                              )}
                              {f.expected_impact && (
                                <span className="font-medium text-[#0e6b44]">
                                  Impact: {f.expected_impact}
                                </span>
                              )}
                            </div>
                          )}

                          {hasSteps && (
                            <div>
                              <button
                                type="button"
                                onClick={() => setExpandedSteps((prev) => ({ ...prev, [f.id]: !prev[f.id] }))}
                                className="inline-flex items-center gap-1 text-[11px] font-medium text-[#57554e] hover:text-[#111110]"
                              >
                                <ListChecks className="h-3 w-3" />
                                {stepsOpen ? 'Hide implementation steps' : `View ${f.action_steps!.length} implementation steps`}
                                {stepsOpen ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                              </button>
                              {stepsOpen && (
                                <ol className="mt-1.5 list-decimal space-y-1 pl-4 text-[11px] text-[#57554e]">
                                  {f.action_steps!.map((step, sIdx) => (
                                    <li key={sIdx}>{step}</li>
                                  ))}
                                </ol>
                              )}
                            </div>
                          )}
                        </div>

                        {!readOnly && (
                          <div className="flex shrink-0 flex-row flex-wrap items-center gap-1.5 sm:flex-col sm:items-stretch">
                            {wfState === 'open' && (
                              <>
                                <button
                                  type="button"
                                  disabled={busy !== null}
                                  onClick={() =>
                                    void runAction(`pd-nh-${f.id}`, async () => {
                                      const r = await api.promoteAuditGap({
                                        repo_name: objective.repo_name,
                                        app_name: objective.app_name,
                                        finding_id: f.id,
                                        finding_title: f.title,
                                        ai_ready: false,
                                      });
                                      return r.finding.github_issue_number
                                        ? `Created GitHub issue #${r.finding.github_issue_number} (needs-human). Mark ai-ready anytime to pick it up.`
                                        : `Created backlog ticket for "${f.title}".`;
                                    })
                                  }
                                  className="inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-white px-3 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                                >
                                  <Ticket className="h-3 w-3 text-[#57554e]" />
                                  {busy === `pd-nh-${f.id}` ? 'Creating…' : 'Create GH Issue'}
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
                                        finding_title: f.title,
                                        ai_ready: true,
                                      });
                                      return `Created GH #${r.finding.github_issue_number || ''} as ai-ready and queued autonomous build${r.job ? ` (${r.job.id})` : ''}.`;
                                    })
                                  }
                                  className="inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-lg bg-[#0e6b44] px-3 py-1.5 text-[11px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                                >
                                  <Zap className="h-3 w-3" />
                                  {busy === `pd-air-${f.id}` ? 'Dispatching…' : 'Pick Up Now (ai-ready)'}
                                </button>
                              </>
                            )}
                            {wfState === 'needs_human' && (
                              <button
                                type="button"
                                disabled={busy !== null}
                                onClick={() =>
                                  void runAction(`pd-air-${f.id}`, async () => {
                                    const r = await api.promoteAuditGap({
                                      repo_name: objective.repo_name,
                                      app_name: objective.app_name,
                                      finding_id: f.id,
                                      finding_title: f.title,
                                      ai_ready: true,
                                    });
                                    return `Marked #${r.finding.github_issue_number} ai-ready & queued worker job${r.job ? ` (${r.job.id})` : ''}.`;
                                  })
                                }
                                className="inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-lg bg-[#0e6b44] px-3 py-1.5 text-[11px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                              >
                                <Zap className="h-3 w-3" />
                                {busy === `pd-air-${f.id}` ? 'Dispatching…' : 'Mark ai-ready & Pick Up'}
                              </button>
                            )}
                            <button
                              type="button"
                              disabled={busy !== null}
                              onClick={() =>
                                void runAction(`pd-orca-${f.id}`, async () => {
                                  const res = await api.orcaHandoff({
                                    kind: 'audit_finding',
                                    repo_name: objective.repo_name,
                                    app_name: objective.app_name,
                                    finding_id: f.id,
                                    focus_pillar: f.pillar,
                                  });
                                  if (!res.ok && res.fallback_deeplink) {
                                    window.location.href = res.fallback_deeplink;
                                  }
                                  return res.message || `Opened recommendation in ${objective.display_name}'s Orca workspace.`;
                                })
                              }
                              className="inline-flex items-center justify-center gap-1 whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                            >
                              Open in Orca
                              <ExternalLink className="h-2.5 w-2.5" />
                            </button>
                          </div>
                        )}
                      </div>
                    </article>
                  );
                })}
              </div>
            );
          })()}
        </section>
      )}

      {/* Open Deliverables, Active Builds & Scoped Backlog */}
      {(appJobs.length > 0 || appPRs.length > 0 || appIssues.length > 0 || appJira.length > 0) && (
        <section className="rounded-2xl border border-[#e5e3dc] bg-white p-5">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <GitPullRequest className="h-4 w-4 text-[#d9481e]" />
            Active Builds, Deliverables &amp; Backlog ({appJobs.length + appPRs.length + appIssues.length + appJira.length})
          </h2>
          {appJobs.length > 0 && (
            <div className="mt-3 space-y-2">
              {appJobs.map((j) => (
                <ActiveBuildCard
                  key={j.id}
                  job={j}
                  objectives={factory?.objectives ?? []}
                  readOnly={readOnly}
                  onRefresh={onRefresh}
                  onNotice={setNotice}
                />
              ))}
            </div>
          )}
          <div className="mt-3 divide-y divide-[#efede7]">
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
