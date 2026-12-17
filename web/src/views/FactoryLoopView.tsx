import {
  AlertTriangle,
  ArrowRight,
  Bot,
  CheckCircle2,
  Cpu,
  ExternalLink,
  GitPullRequest,
  Play,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Target,
  Wrench,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import type { FactoryProject, FactoryStatusResponse, PlannedTicketProposal } from '../types';

interface Props {
  status: FactoryStatusResponse | null;
  projects: FactoryProject[];
  readOnly: boolean;
  onRefresh: () => void;
}

const riskBadgeClass = (risk: string) => {
  switch (risk) {
    case 'low':
      return 'bg-[#e7f4ee] text-[#0e6b44] border-[#b7e2cd]';
    case 'high':
      return 'bg-[#fdeceb] text-[#b42318] border-[#f6c5c2]';
    default:
      return 'bg-[#fef4e5] text-[#9a5504] border-[#f4d7aa]';
  }
};

const severityBadgeClass = (sev: string) => {
  switch (sev) {
    case 'P0':
      return 'bg-[#b42318] text-white';
    case 'P1':
      return 'bg-[#d9481e] text-white';
    case 'P2':
      return 'bg-[#fef4e5] text-[#9a5504] border border-[#f4d7aa]';
    default:
      return 'bg-[#f4f3ee] text-[#57554e] border border-[#e5e3dc]';
  }
};

export function FactoryLoopView({ status, projects, readOnly, onRefresh }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);
  const [selectedRepo, setSelectedRepo] = useState<string>('');
  const [showSettings, setShowSettings] = useState(false);
  const [capInput, setCapInput] = useState<string>('');
  const [pollInput, setPollInput] = useState<string>('');
  const [projOwnerInput, setProjOwnerInput] = useState<string>('');
  const [projNumInput, setProjNumInput] = useState<string>('');
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  const copyCommand = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedCmd(key);
      window.setTimeout(() => setCopiedCmd(null), 1800);
    } catch {
      setBanner(`Copy manually: ${text}`);
    }
  };

  const realRepos = projects.filter((p) => p.name.includes('/') && !p.name.startsWith('org/'));
  const targetRepo = selectedRepo || realRepos[0]?.name || 'matthewmc1/darkfactory';

  const runAction = async (key: string, fn: () => Promise<string>) => {
    setBusy(key);
    setBanner(null);
    try {
      const msg = await fn();
      setBanner(msg);
      onRefresh();
    } catch (e) {
      setBanner(`Error: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusy(null);
    }
  };

  if (!status) {
    return (
      <div className="mx-auto max-w-6xl space-y-4">
        <h1 className="text-xl font-semibold tracking-tight text-[#111110]">Autonomous Factory Loop & SRE</h1>
        <p className="text-sm text-[#57554e]">Loading continuous GitHub loop, risk-gated PR reviews, per-app objectives, and SRE telemetry…</p>
      </div>
    );
  }

  const { config, funnel } = status;

  return (
    <div className="mx-auto max-w-6xl space-y-6 pb-16">
      {/* Header & Controls */}
      <div className="flex flex-wrap items-start justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Continuous Risk-Gated Factory · Stage 1 Local → Stage 2 GCP Hub + Mac Fleet
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-[#111110]">
            Autonomous Factory Loop & SRE Plane
          </h1>
          <p className="mt-1 max-w-2xl text-sm text-[#57554e]">
            Objective Planner proposes <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">needs-human</code> tickets →
            you approve to <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">ai-ready</code> → workers raise PRs →
            cross-harness adversarial review + static risk floor auto-merges <strong>low risk</strong> and escalates <strong>medium / high</strong>.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            aria-label="Target repository"
            value={targetRepo}
            onChange={(e) => setSelectedRepo(e.target.value)}
            className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-2 text-xs font-medium text-[#111110]"
          >
            {realRepos.length === 0 ? (
              <option value="matthewmc1/darkfactory">matthewmc1/darkfactory</option>
            ) : (
              realRepos.map((r) => (
                <option key={r.id} value={r.name}>
                  {r.name}
                </option>
              ))
            )}
          </select>

          {!readOnly && (
            <>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('labels', async () => {
                    const res = await api.initFactoryLabels(targetRepo);
                    return `Synced ${res.labels} standardized factory labels onto ${res.repo}.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] transition hover:border-[#111110] disabled:opacity-50"
              >
                <Wrench className="h-3.5 w-3.5" />
                {busy === 'labels' ? 'Syncing…' : 'Init Labels'}
              </button>

              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('tick', async () => {
                    const res = await api.triggerFactoryTick(targetRepo);
                    const r = res.report;
                    return `Loop tick complete: ${r.objectives_scanned} objectives, ${r.ai_ready_queued.length} ai-ready queued, ${r.prs_reviewed.length} PRs reviewed, ${r.prs_auto_merged.length} auto-merged, ${r.prs_escalated.length} escalated.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28] disabled:opacity-50"
              >
                <Play className="h-3.5 w-3.5 text-[#d9481e]" />
                {busy === 'tick' ? 'Running Loop…' : 'Run Loop Tick'}
              </button>
            </>
          )}
        </div>
      </div>

      {banner && (
        <div className="flex items-center justify-between rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110] shadow-xs">
          <span>{banner}</span>
          <button type="button" onClick={() => setBanner(null)} className="text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* Live Pipeline Funnel */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {[
          { label: 'Needs Human', value: funnel.needs_human_issues, sub: 'awaiting ai-ready', accent: funnel.needs_human_issues > 0 },
          { label: 'AI Ready', value: funnel.ai_ready_issues, sub: 'cleared for pickup', accent: false },
          { label: 'Worker Queue', value: funnel.queued_jobs + funnel.active_jobs, sub: `${funnel.active_jobs} active · ${funnel.queued_jobs} queued`, accent: false },
          { label: 'Escalated PRs', value: funnel.escalated_prs, sub: 'medium / high risk', accent: funnel.escalated_prs > 0 },
          { label: 'Auto-Merged Today', value: funnel.auto_merged_today, sub: `cap ${config.daily_auto_merge_cap}/day`, accent: false },
          { label: 'Open SRE Incidents', value: funnel.open_incidents, sub: 'OTel / GCP alerts', accent: funnel.open_incidents > 0 },
        ].map((card) => (
          <div key={card.label} className="rounded-xl border border-[#e5e3dc] bg-white p-3.5">
            <div className="text-[11px] font-medium text-[#8a877f]">{card.label}</div>
            <div className={`mt-1 text-2xl font-semibold tabular-nums ${card.accent ? 'text-[#d9481e]' : 'text-[#111110]'}`}>
              {card.value}
            </div>
            <div className="mt-0.5 text-[11px] text-[#57554e]">{card.sub}</div>
          </div>
        ))}
      </div>

      {/* Defense-in-Depth Policy Bar */}
      <div className="rounded-xl border border-[#e5e3dc] bg-white px-4 py-3 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <span className="inline-flex items-center gap-1.5 font-medium text-[#111110]">
              <ShieldCheck className="h-4 w-4 text-[#0e6b44]" />
              Autonomous Loop:
            </span>
            <button
              type="button"
              disabled={readOnly || busy !== null}
              onClick={() =>
                runAction('toggle-loop', async () => {
                  await api.updateFactoryConfig({ enabled: !config.enabled });
                  return `Continuous background GitHub loop ${!config.enabled ? 'ENABLED' : 'PAUSED'}.`;
                })
              }
              className={`rounded-full border px-2.5 py-0.5 font-semibold transition ${
                config.enabled
                  ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
                  : 'border-[#e5e3dc] bg-[#f4f3ee] text-[#57554e]'
              }`}
            >
              {config.enabled ? `LOOP ON (${config.poll_interval_sec}s)` : 'LOOP PAUSED'}
            </button>
            <button
              type="button"
              disabled={readOnly || busy !== null}
              onClick={() =>
                runAction('toggle-am', async () => {
                  await api.updateFactoryConfig({ auto_merge_enabled: !config.auto_merge_enabled });
                  return `Low-risk auto-merge ${!config.auto_merge_enabled ? 'ENABLED' : 'PAUSED (dry-run)'}.`;
                })
              }
              className={`rounded-full border px-2.5 py-0.5 font-semibold transition ${
                config.auto_merge_enabled
                  ? 'border-[#b7e2cd] bg-[#e7f4ee] text-[#0e6b44]'
                  : 'border-[#f4d7aa] bg-[#fef4e5] text-[#9a5504]'
              }`}
            >
              {config.auto_merge_enabled ? 'LOW RISK AUTO-MERGE ON' : 'DRY-RUN (HUMAN MERGE ONLY)'}
            </button>
            <span className="text-[#57554e]">
              Static Floor: auth / billing / infra / CI / migrations forced ≥ <strong>medium</strong>
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-3 text-[11px] text-[#57554e]">
            <span>
              Webhooks:{' '}
              <strong className={status.github_webhook_configured ? 'text-[#0e6b44]' : 'text-[#8a877f]'}>
                {status.github_webhook_configured ? 'HMAC Active' : 'Polling (Stage 1)'}
              </strong>
            </span>
            <span>
              Project v2:{' '}
              <span className={status.project_v2_ready ? 'font-semibold text-[#0e6b44]' : 'font-medium text-[#9a5504]'}>
                {status.project_v2_ready ? 'Synced' : 'Needs `gh auth refresh -s project`'}
              </span>
            </span>
            {!readOnly && (
              <button
                type="button"
                onClick={() => {
                  setCapInput(String(config.daily_auto_merge_cap));
                  setPollInput(String(config.poll_interval_sec));
                  setProjOwnerInput(config.github_project_owner || '');
                  setProjNumInput(String(config.github_project_number || 0));
                  setShowSettings((v) => !v);
                }}
                className="rounded border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 font-medium text-[#111110] hover:border-[#111110]"
              >
                {showSettings ? 'Hide Policy' : 'Edit Policy'}
              </button>
            )}
          </div>
        </div>

        {showSettings && !readOnly && (
          <div className="mt-3 grid gap-3 border-t border-[#e5e3dc] pt-3 sm:grid-cols-5">
            <label className="block">
              <span className="text-[10px] font-semibold uppercase text-[#8a877f]">Poll Interval (s)</span>
              <input
                type="number"
                min={15}
                value={pollInput}
                onChange={(e) => setPollInput(e.target.value)}
                className="mt-1 w-full rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
              />
            </label>
            <label className="block">
              <span className="text-[10px] font-semibold uppercase text-[#8a877f]">Daily Auto-Merge Cap</span>
              <input
                type="number"
                min={0}
                value={capInput}
                onChange={(e) => setCapInput(e.target.value)}
                className="mt-1 w-full rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
              />
            </label>
            <label className="block">
              <span className="text-[10px] font-semibold uppercase text-[#8a877f]">GitHub Project Owner</span>
              <input
                type="text"
                placeholder="your-org"
                value={projOwnerInput}
                onChange={(e) => setProjOwnerInput(e.target.value)}
                className="mt-1 w-full rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
              />
            </label>
            <label className="block">
              <span className="text-[10px] font-semibold uppercase text-[#8a877f]">Project v2 #</span>
              <input
                type="number"
                min={0}
                value={projNumInput}
                onChange={(e) => setProjNumInput(e.target.value)}
                className="mt-1 w-full rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110]"
              />
            </label>
            <div className="flex items-end">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('save-policy', async () => {
                    await api.updateFactoryConfig({
                      poll_interval_sec: Math.max(15, Number(pollInput) || 60),
                      daily_auto_merge_cap: Math.max(0, Number(capInput) || 0),
                      github_project_owner: projOwnerInput.trim(),
                      github_project_number: Math.max(0, Number(projNumInput) || 0),
                    });
                    setShowSettings(false);
                    return 'Updated autonomous factory loop policy and GitHub Project v2 settings.';
                  })
                }
                className="w-full rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
              >
                Save Policy
              </button>
            </div>
          </div>
        )}
      </div>

      {/* Section 1: Adversarial PR Risk Queue & Needs-Human Issue Promotion */}
      <div className="grid gap-5 lg:grid-cols-12">
        {/* PR Risk Queue */}
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5 lg:col-span-7">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <GitPullRequest className="h-4 w-4 text-[#111110]" />
              <h2 className="text-sm font-semibold text-[#111110]">Adversarial PR Risk Queue</h2>
            </div>
            <span className="text-xs text-[#8a877f]">{status.pr_reviews.length} tracked PRs</span>
          </div>

          {status.pr_reviews.length === 0 ? (
            <p className="mt-4 rounded-lg border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
              No PR reviews recorded yet. Click <strong>Run Loop Tick</strong> to evaluate open PRs with the deterministic static risk floor + cross-harness adversarial reviewer.
            </p>
          ) : (
            <div className="mt-3 space-y-3">
              {status.pr_reviews.map((pr) => (
                <div key={pr.id} className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6]/60 p-3.5">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase ${riskBadgeClass(pr.effective_risk)}`}>
                          {pr.effective_risk} risk
                        </span>
                        <span className="rounded bg-[#eceae3] px-1.5 py-0.5 text-[10px] font-medium text-[#57554e]">
                          {pr.state.replace(/_/g, ' ')}
                        </span>
                        <span className="text-[11px] font-mono-code text-[#8a877f]">
                          {pr.repo_name}#{pr.pr_number}
                        </span>
                      </div>
                      <div className="mt-1 flex items-center gap-1.5 text-sm font-medium text-[#111110]">
                        <span className="truncate">{pr.title}</span>
                        {pr.pr_url && (
                          <a href={pr.pr_url} target="_blank" rel="noreferrer" className="text-[#8a877f] hover:text-[#111110]">
                            <ExternalLink className="h-3.5 w-3.5" />
                          </a>
                        )}
                      </div>
                      <div className="mt-1 flex flex-wrap gap-3 text-[11px] text-[#57554e]">
                        <span>Builder → Reviewer: <strong>{pr.builder_runner || 'agent'}</strong> → <strong>{pr.reviewer_runner || 'pending'}</strong></span>
                        <span>Static floor: <strong>{pr.static_risk_floor}</strong></span>
                        <span>AI: <strong>{pr.ai_verdict}</strong> ({pr.ai_risk_level})</span>
                        <span>CI: <strong>{pr.ci_status}</strong></span>
                      </div>
                      {pr.static_reasons.length > 0 && (
                        <div className="mt-1.5 text-[11px] text-[#9a5504]">
                          Floor triggers: {pr.static_reasons.join(' · ')}
                        </div>
                      )}
                      {pr.review_summary && (
                        <p className="mt-1.5 text-xs text-[#57554e]">{pr.review_summary}</p>
                      )}
                    </div>

                    {!readOnly && pr.state !== 'auto_merged' && pr.state !== 'approved_merged' && (
                      <div className="flex shrink-0 flex-col gap-1.5">
                        <button
                          type="button"
                          disabled={busy !== null}
                          onClick={() =>
                            runAction(`merge-${pr.id}`, async () => {
                              await api.approveAndMergePR(pr.id);
                              return `Approved & squash-merged PR #${pr.pr_number}.`;
                            })
                          }
                          className="inline-flex items-center justify-center gap-1 rounded-lg bg-[#111110] px-2.5 py-1.5 text-[11px] font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
                        >
                          <CheckCircle2 className="h-3 w-3 text-[#d9481e]" />
                          Approve & Merge
                        </button>
                        <button
                          type="button"
                          disabled={busy !== null}
                          onClick={() =>
                            runAction(`rev-${pr.id}`, async () => {
                              await api.reviewSinglePR(pr.repo_name, pr.pr_number);
                              return `Re-ran adversarial review for ${pr.repo_name}#${pr.pr_number}.`;
                            })
                          }
                          className="inline-flex items-center justify-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                        >
                          <RefreshCw className="h-3 w-3" />
                          Re-Review
                        </button>
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* Needs-Human Approval Gate -> ai-ready */}
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5 lg:col-span-5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <ShieldAlert className="h-4 w-4 text-[#d9481e]" />
              <h2 className="text-sm font-semibold text-[#111110]">Needs Human → AI Ready Gate</h2>
            </div>
            <span className="text-xs text-[#8a877f]">{status.needs_human_issues.length} waiting</span>
          </div>

          {status.needs_human_issues.length === 0 ? (
            <p className="mt-4 rounded-lg border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
              No open <code className="rounded bg-white px-1 py-0.5">needs-human</code> GitHub tickets waiting right now. Run the Objective Planner below to pitch KPI-driven tickets.
            </p>
          ) : (
            <div className="mt-3 max-h-96 space-y-2.5 overflow-y-auto pr-1">
              {status.needs_human_issues.map((iss) => (
                <div key={iss.id} className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6]/60 p-3">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5 text-[11px] text-[#8a877f]">
                        <span className="font-mono-code">{iss.repo_name}#{iss.github_number}</span>
                        {iss.html_url && (
                          <a href={iss.html_url} target="_blank" rel="noreferrer" className="hover:text-[#111110]">
                            <ExternalLink className="h-3 w-3" />
                          </a>
                        )}
                      </div>
                      <div className="mt-0.5 text-xs font-medium text-[#111110]">{iss.title}</div>
                      <div className="mt-1.5 flex flex-wrap gap-1">
                        {iss.labels.slice(0, 5).map((l) => (
                          <span key={l} className="rounded bg-[#eceae3] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                            {l}
                          </span>
                        ))}
                      </div>
                    </div>
                    {!readOnly && iss.github_number > 0 && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          runAction(`approve-iss-${iss.id}`, async () => {
                            const res = await api.approveIssueAIReady(iss.repo_name, iss.github_number);
                            return `Approved ${iss.repo_name}#${iss.github_number} -> ai-ready (queued worker job ${res.job.id}).`;
                          })
                        }
                        className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-[#0e6b44] px-2.5 py-1.5 text-[11px] font-medium text-white hover:opacity-90 disabled:opacity-50"
                      >
                        ai-ready
                        <ArrowRight className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      {/* Section 2: Standardized apps/* Objective Functions & Continuous Planner */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex items-center gap-2">
              <Target className="h-4 w-4 text-[#d9481e]" />
              <h2 className="text-sm font-semibold text-[#111110]">Monorepo Apps & Objective Functions (`apps/*/objective.yaml`)</h2>
            </div>
            <p className="mt-0.5 text-xs text-[#57554e]">
              Every app defines its North Star metric, KPI targets, SLO guardrails, and workstreams. Objective Planner pitches all proposals as <code className="rounded bg-[#f4f3ee] px-1">needs-human</code>.
            </p>
          </div>
          {!readOnly && (
            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('scan-obj', async () => {
                    const res = await api.scanObjectives();
                    return `Scanned ${res.objectives.length} app objective manifest(s).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                Scan Objectives
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('plan-preview', async () => {
                    const res = await api.runObjectivePlanner(targetRepo, false);
                    setProposals(res.proposals);
                    return `Planner generated ${res.proposals.length} KPI-driven proposal(s) (preview only — not posted to GitHub).`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5 text-[#d9481e]" />
                Preview Planner
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('plan-create', async () => {
                    const res = await api.runObjectivePlanner(targetRepo, true);
                    setProposals(res.proposals);
                    const created = res.proposals.filter((p) => p.created).length;
                    return `Planner opened ${created} new needs-human ticket(s) on GitHub for ${targetRepo}.`;
                  })
                }
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
              >
                <Bot className="h-3.5 w-3.5 text-[#d9481e]" />
                Pitch `needs-human` Tickets
              </button>
            </div>
          )}
        </div>

        <div className="mt-4 grid gap-3 md:grid-cols-2">
          {status.objectives.map((obj) => {
            const pct = obj.north_star_target > 0 ? Math.min(100, Math.round((obj.north_star_current / obj.north_star_target) * 100)) : 0;
            return (
              <div key={obj.id} className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60 p-4">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="text-sm font-semibold text-[#111110]">{obj.display_name}</span>
                      <span className="rounded bg-[#eceae3] px-1.5 py-0.5 text-[10px] font-mono-code text-[#57554e]">
                        {obj.manifest_path}
                      </span>
                    </div>
                    <p className="mt-1 text-xs text-[#57554e]">{obj.mission}</p>
                  </div>
                  <div className="text-right">
                    <div className="text-[10px] uppercase tracking-wider text-[#8a877f]">KPI Gap</div>
                    <div className="text-base font-semibold tabular-nums text-[#d9481e]">{obj.gap_score}/100</div>
                  </div>
                </div>

                {obj.north_star_metric && (
                  <div className="mt-3">
                    <div className="flex items-center justify-between text-[11px]">
                      <span className="font-medium text-[#111110]">North Star: {obj.north_star_metric}</span>
                      <span className="tabular-nums text-[#57554e]">
                        {obj.north_star_current}{obj.north_star_unit} / {obj.north_star_target}{obj.north_star_unit} ({pct}%)
                      </span>
                    </div>
                    <div className="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-[#e5e3dc]">
                      <div className="h-full rounded-full bg-[#111110]" style={{ width: `${pct}%` }} />
                    </div>
                  </div>
                )}

                {obj.kpis.length > 0 && (
                  <div className="mt-3 space-y-1">
                    {obj.kpis.map((k) => (
                      <div key={k.id} className="flex items-center justify-between text-[11px] text-[#57554e]">
                        <span>
                          <span className="mr-1.5 rounded bg-white px-1 py-0.5 text-[10px] font-medium text-[#8a877f] ring-1 ring-[#e5e3dc]">
                            {k.workstream || 'product'}
                          </span>
                          {k.label}
                        </span>
                        <span className="tabular-nums font-medium text-[#111110]">
                          {k.current}{k.unit} → {k.target}{k.unit}
                        </span>
                      </div>
                    ))}
                  </div>
                )}

                <div className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-[#e5e3dc] pt-2 text-[11px] text-[#8a877f]">
                  <span>Weight: {obj.portfolio_weight}% · SLO p95 ≤ {obj.slo_guardrails.p95_latency_ms}ms</span>
                  <span>OTel: {obj.observability.otel_service_name || obj.app_name}</span>
                </div>
              </div>
            );
          })}
        </div>

        {proposals.length > 0 && (
          <div className="mt-4 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] p-3.5">
            <div className="text-xs font-semibold text-[#111110]">Latest Objective Planner Proposals ({proposals.length})</div>
            <div className="mt-2 space-y-2">
              {proposals.map((p, idx) => (
                <div key={idx} className="flex flex-wrap items-center justify-between gap-2 rounded bg-white px-3 py-2 text-xs ring-1 ring-[#e5e3dc]">
                  <div>
                    <span className="font-medium text-[#111110]">{p.title}</span>
                    <div className="text-[11px] text-[#57554e]">{p.expected_impact}</div>
                  </div>
                  <span className="rounded-full bg-[#fef4e5] px-2 py-0.5 text-[10px] font-semibold text-[#9a5504]">
                    {p.created ? `Created #${p.github_number} (needs-human)` : 'Preview (needs-human)'}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>

      {/* Section 3: SRE Observability Incidents & Hub <-> Worker Fleet */}
      <div className="grid gap-5 lg:grid-cols-12">
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5 lg:col-span-7">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2">
                <AlertTriangle className="h-4 w-4 text-[#d9481e]" />
                <h2 className="text-sm font-semibold text-[#111110]">SRE Observability & Incident Triage</h2>
              </div>
              <p className="mt-0.5 text-[11px] text-[#57554e]">
                GCP Cloud Monitoring / OTel webhook endpoint: <code className="rounded bg-[#f4f3ee] px-1">POST /api/v1/sre/webhooks/gcp</code>
              </p>
            </div>
            {!readOnly && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  runAction('sim-inc', async () => {
                    const svc = status.objectives[0]?.observability.gcp_service || 'darkfactory-hub';
                    const res = await api.simulateGCPIncident(svc, `Cloud Run 5xx Spike (${svc})`, 'P1');
                    return `Ingested & triaged simulated ${res.incident.severity} incident (${res.incident.id}).`;
                  })
                }
                className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                Simulate GCP Alert
              </button>
            )}
          </div>

          {status.incidents.length === 0 ? (
            <p className="mt-4 rounded-lg border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
              No active SRE incidents. Wire GCP Cloud Monitoring webhooks here or click <strong>Simulate GCP Alert</strong> to verify automatic commit correlation & triage.
            </p>
          ) : (
            <div className="mt-3 space-y-2.5">
              {status.incidents.map((inc) => (
                <div key={inc.id} className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6]/60 p-3">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className={`rounded px-1.5 py-0.5 text-[10px] font-bold ${severityBadgeClass(inc.severity)}`}>
                          {inc.severity}
                        </span>
                        <span className="rounded bg-[#eceae3] px-1.5 py-0.5 text-[10px] font-medium text-[#57554e]">
                          {inc.status}
                        </span>
                        <span className="font-mono-code text-[11px] text-[#8a877f]">
                          {inc.service_name || inc.app_name || 'unmapped'}
                        </span>
                      </div>
                      <div className="mt-1 text-xs font-semibold text-[#111110]">{inc.title}</div>
                      {inc.triage_notes && <p className="mt-1 text-[11px] text-[#57554e]">{inc.triage_notes}</p>}
                      {inc.suspect_sha && (
                        <div className="mt-1 font-mono-code text-[10px] text-[#8a877f]">
                          Suspect SHA: {inc.suspect_sha.slice(0, 10)} ({inc.suspect_author})
                        </div>
                      )}
                    </div>
                    {!readOnly && inc.status !== 'resolved' && (
                      <div className="flex shrink-0 gap-1.5">
                        {!inc.github_issue_number && (
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              runAction(`tri-${inc.id}`, async () => {
                                const res = await api.triageSREIncident(inc.id, true);
                                return res.incident.github_issue_number
                                  ? `Raised GitHub incident #${res.incident.github_issue_number}.`
                                  : `Re-triaged incident ${inc.id}.`;
                              })
                            }
                            className="rounded-lg bg-[#111110] px-2.5 py-1 text-[11px] font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
                          >
                            Raise Ticket
                          </button>
                        )}
                        <button
                          type="button"
                          disabled={busy !== null}
                          onClick={() =>
                            runAction(`res-${inc.id}`, async () => {
                              await api.resolveSREIncident(inc.id);
                              return `Resolved incident ${inc.id}.`;
                            })
                          }
                          className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                        >
                          Resolve
                        </button>
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>

        {/* Hub <-> Worker Fleet (Stage 2 Ready) */}
        <section className="rounded-xl border border-[#e5e3dc] bg-white p-5 lg:col-span-5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Cpu className="h-4 w-4 text-[#111110]" />
              <h2 className="text-sm font-semibold text-[#111110]">Hub ↔ Worker Fleet</h2>
            </div>
            <span className="text-xs text-[#8a877f]">{status.workers.length} node(s)</span>
          </div>
          <p className="mt-0.5 text-[11px] text-[#57554e]">
            Stage 1 runs locally here; Stage 2 splits Hub to GCP while your dedicated Mac polls <code className="rounded bg-[#f4f3ee] px-1">/api/v1/workers/jobs/lease</code> over Tailscale.
          </p>

          <div className="mt-3 space-y-2">
            {status.workers.map((w) => (
              <div key={w.id} className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6]/60 p-3 text-xs">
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
            ))}
          </div>

          {status.jobs.length > 0 && (
            <div className="mt-4">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">Recent Worker Jobs</div>
              <div className="mt-1.5 space-y-1.5">
                {status.jobs.slice(0, 6).map((j) => (
                  <div key={j.id} className="flex items-center justify-between rounded border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-[11px]">
                    <span className="truncate font-medium text-[#111110]">
                      {j.github_issue_number ? `#${j.github_issue_number} ` : ''}{j.title}
                    </span>
                    <span className="ml-2 shrink-0 rounded bg-[#eceae3] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                      {j.status}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Connect Autonomous Mac Worker CLI / LaunchAgent */}
          <div className="mt-4 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] p-3 text-[11px]">
            <div className="font-semibold text-[#111110]">Run Autonomous Mac Worker (`df worker`)</div>
            <div className="mt-2 space-y-1.5">
              {[
                { key: 'local', label: 'Stage 1 Local', cmd: './bin/df worker --hub http://127.0.0.1:8443 --max-slots 2' },
                { key: 'launchd', label: 'Stage 2 24/7 LaunchAgent', cmd: './bin/df worker install-launchd --hub https://darkfactory.<tailnet>.ts.net --max-slots 3' },
              ].map((item) => (
                <div key={item.key} className="flex items-center justify-between gap-2 rounded bg-white px-2 py-1.5 ring-1 ring-[#e5e3dc]">
                  <div className="min-w-0 flex-1">
                    <div className="text-[10px] font-medium text-[#8a877f]">{item.label}</div>
                    <code className="block truncate font-mono-code text-[10px] text-[#111110]">{item.cmd}</code>
                  </div>
                  <button
                    type="button"
                    onClick={() => void copyCommand(item.key, item.cmd)}
                    className="shrink-0 rounded border border-[#e5e3dc] px-2 py-0.5 text-[10px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                  >
                    {copiedCmd === item.key ? 'Copied' : 'Copy'}
                  </button>
                </div>
              ))}
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}
