import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Code2,
  ExternalLink,
  GitPullRequest,
  Play,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  XCircle,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { buildOrcaOrchestrationURL, buildOrcaWorktreeURL } from '../orca';
import type { Approval, FactoryProject, FactoryStatusResponse, Run } from '../types';

interface Props {
  factory: FactoryStatusResponse | null;
  approvals: Approval[];
  runs: Run[];
  projects: FactoryProject[];
  readOnly: boolean;
  onRefresh: () => void;
  onSelectRun: (runId: string) => void;
}

const riskPill = (risk: string) => {
  switch (risk) {
    case 'low':
      return 'bg-[#e7f4ee] text-[#0e6b44] border-[#b7e2cd]';
    case 'high':
      return 'bg-[#fdeceb] text-[#b42318] border-[#f6c5c2]';
    default:
      return 'bg-[#fef4e5] text-[#9a5504] border-[#f4d7aa]';
  }
};

const sevPill = (sev: string) => {
  switch (sev) {
    case 'P0':
      return 'bg-[#b42318] text-white';
    case 'P1':
      return 'bg-[#d9481e] text-white';
    default:
      return 'bg-[#fef4e5] text-[#9a5504] border border-[#f4d7aa]';
  }
};

export function DecisionsView({ factory, approvals, runs, projects, readOnly, onRefresh, onSelectRun }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedDiff, setExpandedDiff] = useState<Record<string, { diff: string; loading?: boolean; error?: string }>>({});

  const repoPathMap = new Map(projects.map((p) => [p.name, p.local_path || p.name]));

  const togglePRDiff = async (prId: string) => {
    if (expandedDiff[prId]) {
      setExpandedDiff((prev) => {
        const next = { ...prev };
        delete next[prId];
        return next;
      });
      return;
    }
    setExpandedDiff((prev) => ({ ...prev, [prId]: { diff: '', loading: true } }));
    try {
      const res = await api.getPRDiff(prId);
      setExpandedDiff((prev) => ({ ...prev, [prId]: { diff: res.diff || '(empty diff)' } }));
    } catch (e) {
      setExpandedDiff((prev) => ({
        ...prev,
        [prId]: { diff: '', error: e instanceof Error ? e.message : 'Failed to load diff' },
      }));
    }
  };

  const realRepos = projects.filter((p) => p.name.includes('/') && !p.name.startsWith('org/'));
  const [tickRepo, setTickRepo] = useState<string>('');
  const activeRepo = tickRepo || realRepos[0]?.name || '';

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

  const escalatedPRs = (factory?.pr_reviews ?? []).filter(
    (pr) => pr.state === 'escalated_human' || pr.state === 'pending_review',
  );
  const needsHumanIssues = factory?.needs_human_issues ?? [];
  const openIncidents = (factory?.incidents ?? []).filter((i) => i.status !== 'resolved');
  const pendingGuardApprovals = approvals.filter((a) => a.status === 'pending' && a.kind !== 'pr_merge');
  const activeAgents = runs.filter((r) => r.state === 'working' || r.state === 'starting').length + (factory?.funnel.active_jobs ?? 0);
  const totalDecisions = escalatedPRs.length + needsHumanIssues.length + openIncidents.length + pendingGuardApprovals.length;

  return (
    <div className="mx-auto max-w-5xl space-y-6 pb-16">
      {/* Calm Editorial Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Human-in-the-Loop Action Queue
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-[#111110]">Decisions</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Approve <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">needs-human</code> tickets into{' '}
            <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">ai-ready</code>, review medium/high-risk PRs, and triage live SRE alerts.
          </p>
        </div>

        {!readOnly && (
          <div className="flex flex-wrap items-center gap-2">
            {realRepos.length > 0 && (
              <select
                aria-label="Loop repository filter"
                value={activeRepo}
                onChange={(e) => setTickRepo(e.target.value)}
                className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-2 text-xs font-medium text-[#111110]"
              >
                <option value="">All Repos</option>
                {realRepos.map((r) => (
                  <option key={r.id} value={r.name}>
                    {r.name}
                  </option>
                ))}
              </select>
            )}
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                runAction('tick', async () => {
                  const res = await api.triggerFactoryTick(activeRepo);
                  const r = res.report;
                  return `Loop tick complete · ${r.ai_ready_queued.length} queued · ${r.prs_auto_merged.length} auto-merged · ${r.prs_escalated.length} escalated.`;
                })
              }
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28] disabled:opacity-50"
            >
              <Play className="h-3.5 w-3.5 text-[#d9481e]" />
              {busy === 'tick' ? 'Checking GitHub…' : 'Run Loop Tick'}
            </button>
          </div>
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

      {/* 4-Metric Pulse Strip */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Needs Decision</div>
          <div className={`mt-1 text-2xl font-semibold tabular-nums ${totalDecisions > 0 ? 'text-[#d9481e]' : 'text-[#111110]'}`}>
            {totalDecisions}
          </div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">
            {escalatedPRs.length} PR · {needsHumanIssues.length} ticket · {openIncidents.length} SRE
          </div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Active Agents</div>
          <div className="mt-1 text-2xl font-semibold tabular-nums text-[#111110]">{activeAgents}</div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">{factory?.funnel.queued_jobs ?? 0} queued jobs</div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Auto-Merged Today</div>
          <div className="mt-1 text-2xl font-semibold tabular-nums text-[#0e6b44]">
            {factory?.funnel.auto_merged_today ?? 0}
          </div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">
            cap {factory?.config.daily_auto_merge_cap ?? 8}/day · low risk only
          </div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Open SRE Incidents</div>
          <div className={`mt-1 text-2xl font-semibold tabular-nums ${openIncidents.length > 0 ? 'text-[#d9481e]' : 'text-[#0e6b44]'}`}>
            {openIncidents.length}
          </div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">GCP / OTel / SLO alerts</div>
        </div>
      </div>

      {/* Empty Calm State */}
      {totalDecisions === 0 && (
        <div className="rounded-2xl border border-[#e5e3dc] bg-white p-10 text-center">
          <ShieldCheck className="mx-auto h-8 w-8 text-[#0e6b44]" />
          <h2 className="mt-3 text-base font-semibold text-[#111110]">Inbox clear — factory running autonomously</h2>
          <p className="mx-auto mt-1 max-w-md text-xs text-[#57554e]">
            No medium/high-risk PRs, <code className="rounded bg-[#f4f3ee] px-1">needs-human</code> tickets, or SRE incidents need your attention right now.
          </p>
        </div>
      )}

      {/* 1. Escalated Medium / High-Risk PRs */}
      {escalatedPRs.length > 0 && (
        <section className="space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <GitPullRequest className="h-4 w-4 text-[#d9481e]" />
              Pull Requests Requiring Human Review ({escalatedPRs.length})
            </h2>
          </div>
          <div className="space-y-2.5">
            {escalatedPRs.map((pr) => (
              <div key={pr.id} className="rounded-xl border border-[#e5e3dc] bg-white p-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase ${riskPill(pr.effective_risk)}`}>
                        {pr.effective_risk} risk
                      </span>
                      <span className="font-mono-code text-xs text-[#8a877f]">
                        {pr.repo_name}#{pr.pr_number}
                      </span>
                      <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                        CI: {pr.ci_status}
                      </span>
                    </div>
                    <div className="mt-1 flex items-center gap-1.5 text-sm font-semibold text-[#111110]">
                      <span>{pr.title}</span>
                      {pr.pr_url && (
                        <a href={pr.pr_url} target="_blank" rel="noreferrer" className="text-[#8a877f] hover:text-[#111110]">
                          <ExternalLink className="h-3.5 w-3.5" />
                        </a>
                      )}
                    </div>
                    <div className="mt-1 flex flex-wrap gap-3 text-xs text-[#57554e]">
                      <span>
                        {pr.builder_runner || 'agent'} → <strong>{pr.reviewer_runner || 'pending'}</strong>
                      </span>
                      <span>Static floor: <strong>{pr.static_risk_floor}</strong></span>
                      <span>{pr.files_changed} files · {pr.lines_changed} lines</span>
                    </div>
                    {pr.static_reasons.length > 0 && (
                      <p className="mt-1.5 text-xs text-[#9a5504]">
                        Guardrail triggers: {pr.static_reasons.join(' · ')}
                      </p>
                    )}
                    {pr.review_summary && (
                      <p className="mt-1 text-xs text-[#57554e]">{pr.review_summary}</p>
                    )}
                    <div className="mt-2.5 flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        onClick={() => void togglePRDiff(pr.id)}
                        className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
                      >
                        <Code2 className="h-3 w-3" />
                        {expandedDiff[pr.id] ? 'Hide Diff' : 'Inspect Diff'}
                        {expandedDiff[pr.id] ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                      </button>
                      <a
                        href={buildOrcaWorktreeURL(repoPathMap.get(pr.repo_name) || pr.repo_name, pr.branch, `pr-${pr.pr_number}`)}
                        className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                        title="Open this PR branch inside Orca Desktop & Mobile ADE"
                      >
                        Open in Orca
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    </div>
                  </div>

                  {!readOnly && (
                    <div className="flex shrink-0 flex-col gap-1.5">
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          runAction(`merge-${pr.id}`, async () => {
                            await api.approveAndMergePR(pr.id);
                            return `Approved & squash-merged ${pr.repo_name}#${pr.pr_number}.`;
                          })
                        }
                        className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
                      >
                        <CheckCircle2 className="h-3.5 w-3.5 text-[#d9481e]" />
                        Approve & Merge
                      </button>
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          runAction(`rereview-${pr.id}`, async () => {
                            await api.reviewSinglePR(pr.repo_name, pr.pr_number);
                            return `Re-ran cross-harness adversarial review for #${pr.pr_number}.`;
                          })
                        }
                        className="inline-flex items-center justify-center gap-1 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                      >
                        <RefreshCw className="h-3 w-3" />
                        Re-Review
                      </button>
                    </div>
                  )}
                </div>
                {expandedDiff[pr.id] && (
                  <div className="mt-3 overflow-x-auto rounded-lg border border-[#e5e3dc] bg-[#161614] p-3 font-mono-code text-[11px] leading-relaxed text-[#f4f3ee]">
                    {expandedDiff[pr.id]?.loading ? (
                      <div className="text-[#a8a69e]">Fetching live unified diff from GitHub…</div>
                    ) : expandedDiff[pr.id]?.error ? (
                      <div className="text-[#fca5a5]">{expandedDiff[pr.id]?.error}</div>
                    ) : (
                      <pre className="whitespace-pre-wrap break-words">
                        {(expandedDiff[pr.id]?.diff ?? '').split('\n').map((line, i) => (
                          <div
                            key={i}
                            className={
                              line.startsWith('+') && !line.startsWith('+++')
                                ? 'bg-[#0e6b44]/25 text-[#86efac]'
                                : line.startsWith('-') && !line.startsWith('---')
                                  ? 'bg-[#b42318]/25 text-[#fca5a5]'
                                  : line.startsWith('@@')
                                    ? 'text-[#93c5fd]'
                                    : ''
                            }
                          >
                            {line}
                          </div>
                        ))}
                      </pre>
                    )}
                  </div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 2. Open SRE Incidents */}
      {openIncidents.length > 0 && (
        <section className="space-y-3">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <AlertTriangle className="h-4 w-4 text-[#d9481e]" />
            Open SRE Incidents ({openIncidents.length})
          </h2>
          <div className="space-y-2.5">
            {openIncidents.map((inc) => (
              <div key={inc.id} className="rounded-xl border border-[#e5e3dc] bg-white p-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className={`rounded px-1.5 py-0.5 text-[10px] font-bold ${sevPill(inc.severity)}`}>
                        {inc.severity}
                      </span>
                      <span className="font-mono-code text-xs text-[#8a877f]">
                        {inc.service_name || inc.app_name}
                      </span>
                      <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                        {inc.status}
                      </span>
                    </div>
                    <div className="mt-1 text-sm font-semibold text-[#111110]">{inc.title}</div>
                    {inc.triage_notes && <p className="mt-1 text-xs text-[#57554e]">{inc.triage_notes}</p>}
                  </div>
                  {!readOnly && (
                    <div className="flex shrink-0 gap-2">
                      {!inc.github_issue_number && (
                        <button
                          type="button"
                          disabled={busy !== null}
                          onClick={() =>
                            runAction(`tri-${inc.id}`, async () => {
                              const r = await api.triageSREIncident(inc.id, true);
                              return r.incident.github_issue_number
                                ? `Opened GitHub incident #${r.incident.github_issue_number}.`
                                : `Triaged ${inc.id}.`;
                            })
                          }
                          className="rounded-lg bg-[#111110] px-3 py-1.5 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
                        >
                          Raise GitHub Ticket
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
                        className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-3 py-1.5 text-xs font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
                      >
                        Resolve
                      </button>
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 3. Needs-Human Tickets -> Approve to ai-ready */}
      {needsHumanIssues.length > 0 && (
        <section className="space-y-3">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <ShieldAlert className="h-4 w-4 text-[#d9481e]" />
            Tickets Awaiting Approval → <code className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-xs">ai-ready</code> ({needsHumanIssues.length})
          </h2>
          <div className="divide-y divide-[#efede7] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
            {needsHumanIssues.map((iss) => (
              <div key={iss.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2 text-xs text-[#8a877f]">
                    <span className="font-mono-code">{iss.repo_name}#{iss.github_number}</span>
                    {iss.html_url && (
                      <a href={iss.html_url} target="_blank" rel="noreferrer" className="hover:text-[#111110]">
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    )}
                    <div className="flex flex-wrap gap-1">
                      {iss.labels.slice(0, 4).map((l) => (
                        <span key={l} className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                          {l}
                        </span>
                      ))}
                    </div>
                  </div>
                  <div className="mt-0.5 text-sm font-medium text-[#111110]">{iss.title}</div>
                </div>
                {!readOnly && iss.github_number > 0 && (
                  <div className="flex shrink-0 items-center gap-1.5">
                    <a
                      href={buildOrcaOrchestrationURL({
                        title: `#${iss.github_number} ${iss.title}`,
                        repoPathOrName: repoPathMap.get(iss.repo_name) || iss.repo_name,
                        prompt: iss.body_markdown || iss.title,
                      })}
                      className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                      title="Open interactively in Orca ADE + Mobile App"
                    >
                      Orca
                    </a>
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        runAction(`air-${iss.id}`, async () => {
                          const r = await api.approveIssueAIReady(iss.repo_name, iss.github_number);
                          return `Promoted ${iss.repo_name}#${iss.github_number} -> ai-ready (job ${r.job.id}).`;
                        })
                      }
                      className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
                    >
                      Approve → ai-ready
                      <ArrowRight className="h-3.5 w-3.5" />
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 4. Live Session Command Guard Approvals */}
      {pendingGuardApprovals.length > 0 && (
        <section className="space-y-3">
          <h2 className="text-sm font-semibold text-[#111110]">Live Session Guard Approvals ({pendingGuardApprovals.length})</h2>
          <div className="space-y-2.5">
            {pendingGuardApprovals.map((ap) => (
              <div key={ap.id} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-white p-4">
                <div className="min-w-0 flex-1">
                  <div className="text-sm font-medium text-[#111110]">{ap.summary}</div>
                  {ap.command_preview && (
                    <code className="mt-1 block truncate rounded bg-[#f4f3ee] px-2 py-1 font-mono-code text-xs text-[#57554e]">
                      {ap.command_preview}
                    </code>
                  )}
                  <button
                    type="button"
                    onClick={() => onSelectRun(ap.run_id)}
                    className="mt-1 text-xs font-medium text-[#57554e] underline hover:text-[#111110]"
                  >
                    Inspect live session
                  </button>
                </div>
                {!readOnly && (
                  <div className="flex shrink-0 gap-2">
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        runAction(`ap-ok-${ap.id}`, async () => {
                          await api.resolveApproval(ap.id, 'approved');
                          return `Approved ${ap.summary}`;
                        })
                      }
                      className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white"
                    >
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      Approve
                    </button>
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() =>
                        runAction(`ap-no-${ap.id}`, async () => {
                          await api.resolveApproval(ap.id, 'denied');
                          return `Denied ${ap.summary}`;
                        })
                      }
                      className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-3 py-1.5 text-xs font-medium text-[#b42318]"
                    >
                      <XCircle className="h-3.5 w-3.5" />
                      Deny
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
