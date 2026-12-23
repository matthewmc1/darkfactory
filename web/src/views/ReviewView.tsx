import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Code2,
  ExternalLink,
  GitPullRequest,
  Package,
  Plus,
  RefreshCw,
  ShieldCheck,
  Ticket,
  XCircle,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { AutomationSessionList } from '../components/AutomationSessionList';
import {
  dedupeAutomationSessions,
  inferIssueApp,
  inferPRApp,
  isDependencyPR,
  productDisplayName,
  tldrSummary,
} from '../lib/format';
import type {
  Approval,
  FactoryProject,
  FactoryStatusResponse,
  OrcaRuntimeStatus,
  PRReview,
} from '../types';

interface Props {
  factory: FactoryStatusResponse | null;
  orca?: OrcaRuntimeStatus | null;
  approvals: Approval[];
  projects: FactoryProject[];
  readOnly: boolean;
  onRefresh: () => void;
  onSelectRun: (runId: string) => void;
}

type ReviewSubTab = 'ship' | 'backlog' | 'sessions';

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

export function ReviewView({ factory, orca, approvals, projects, readOnly, onRefresh, onSelectRun }: Props) {
  const [subTab, setSubTab] = useState<ReviewSubTab>('ship');
  const [selectedApp, setSelectedApp] = useState<string>('');
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedDiff, setExpandedDiff] = useState<Record<string, { diff: string; loading?: boolean; error?: string }>>({});
  const [expandedNotes, setExpandedNotes] = useState<Record<string, boolean>>({});
  const [showDeps, setShowDeps] = useState(false);

  // Collapsible Jira Sync & Direct Import drawer state
  const [showJiraPanel, setShowJiraPanel] = useState(false);
  const [jiraKey, setJiraKey] = useState('');
  const [jiraTitle, setJiraTitle] = useState('');
  const [jiraTargetRepo, setJiraTargetRepo] = useState('');
  const [jiraTargetApp, setJiraTargetApp] = useState('');
  const [jiraBaseURL, setJiraBaseURL] = useState('');
  const [jiraProjects, setJiraProjects] = useState('');
  const [jiraConfigLoaded, setJiraConfigLoaded] = useState(false);

  const realRepos = projects.filter((p) => p.name.includes('/') && !p.name.startsWith('org/'));
  const objectives = factory?.objectives ?? [];
  const jiraStatus = factory?.jira_status;
  const jiraConfig = factory?.jira_config;
  if (jiraConfig && !jiraConfigLoaded) {
    setJiraBaseURL(jiraConfig.base_url || '');
    setJiraProjects((jiraConfig.project_keys ?? []).join(', '));
    setJiraTargetRepo(jiraConfig.default_repo || realRepos[0]?.name || '');
    setJiraConfigLoaded(true);
  }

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

  const handoffToOrca = (
    key: string,
    payload: {
      kind: 'pr' | 'issue' | 'app';
      id?: string;
      repo_name?: string;
      app_name?: string;
      pr_number?: number;
      issue_number?: number;
    },
  ) =>
    runAction(key, async () => {
      const res = await api.orcaHandoff(payload);
      if (!res.ok && res.fallback_deeplink) {
        window.location.href = res.fallback_deeplink;
      }
      return res.message || `Opened in Orca (${res.action}).`;
    });

  // Product chips using clean human names (`AstraSign`, `Verifund`, `Exotherm`, `darkfactory`)
  const productChips = objectives.map((o) => ({ key: o.app_name, label: o.display_name }));

  const matchesProduct = (appName: string) => {
    if (!selectedApp) return true;
    if (selectedApp === '__platform__') return appName === '';
    return appName.toLowerCase() === selectedApp.toLowerCase();
  };

  const allOpenPRs = (factory?.pr_reviews ?? []).filter(
    (pr) => pr.state === 'escalated_human' || pr.state === 'pending_review',
  );
  const scopedPRs = allOpenPRs.filter((pr) => matchesProduct(inferPRApp(pr)));
  const productPRs = scopedPRs.filter((pr) => !isDependencyPR(pr));
  const maintenancePRs = scopedPRs.filter((pr) => isDependencyPR(pr));

  const openIncidents = (factory?.incidents ?? []).filter(
    (i) => i.status !== 'resolved' && matchesProduct(i.app_name || ''),
  );
  const guardApprovals = approvals.filter((a) => a.status === 'pending' && a.kind !== 'pr_merge');

  const backlogIssues = (factory?.needs_human_issues ?? []).filter((iss) => matchesProduct(inferIssueApp(iss)));
  const aiReadyIssues = (factory?.ai_ready_issues ?? []).filter((iss) => matchesProduct(inferIssueApp(iss)));
  const activeWorkerJobs = (factory?.jobs ?? []).filter(
    (j) => (j.status === 'queued' || j.status === 'leased' || j.status === 'running') && matchesProduct(j.app_name || ''),
  );
  const jiraTickets = (factory?.jira_tickets ?? []).filter((tk) => matchesProduct(tk.app_name || ''));

  const reviewSessions = dedupeAutomationSessions(factory?.automation_sessions ?? []).filter(
    (s) => s.delivery_status === 'awaiting_review' && matchesProduct(s.app_name || ''),
  );

  const shipCount = scopedPRs.length + openIncidents.length + guardApprovals.length;
  const backlogCount = backlogIssues.length + jiraTickets.filter((t) => t.workflow_state === 'needs_human').length;

  const orcaWorkspaces = orca?.workspaces ?? [];
  const hasOrcaPR = (n: number) => orcaWorkspaces.some((w) => !w.is_archived && w.linked_pr === n);
  const hasOrcaIssue = (n: number) => orcaWorkspaces.some((w) => !w.is_archived && w.linked_issue === n);

  const renderPRCard = (pr: PRReview) => {
    const prApp = inferPRApp(pr);
    const productName = productDisplayName(prApp, objectives, pr.repo_name);
    const inOrca = hasOrcaPR(pr.pr_number);
    const fullOpen = Boolean(expandedNotes[pr.id]);
    const shortText = tldrSummary(pr.review_summary, 155);
    const hasMoreText = (pr.review_summary || '').trim().length > shortText.length + 10;

    return (
      <article key={pr.id} className="min-w-0 rounded-2xl border border-[#e5e3dc] bg-white p-4 sm:p-5">
        <div className="flex flex-col gap-3.5 sm:flex-row sm:items-start sm:justify-between">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="rounded-md bg-[#f4f3ee] px-2 py-0.5 text-[10px] font-semibold text-[#111110]">
                {productName}
              </span>
              <span className={`whitespace-nowrap rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase ${riskPill(pr.effective_risk)}`}>
                {pr.effective_risk} risk
              </span>
              <span
                className={`whitespace-nowrap rounded-md px-1.5 py-0.5 text-[10px] font-medium ${
                  pr.ci_status === 'passing'
                    ? 'bg-[#e7f4ee] text-[#0e6b44]'
                    : pr.ci_status === 'failing'
                      ? 'bg-[#fdeceb] text-[#b42318]'
                      : 'bg-[#f4f3ee] text-[#57554e]'
                }`}
              >
                Checks: {pr.ci_status}
              </span>
              <span className="font-mono-code text-[11px] text-[#8a877f]">#{pr.pr_number}</span>
              {inOrca && (
                <span className="whitespace-nowrap rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                  Orca thread active
                </span>
              )}
            </div>

            <div className="mt-1.5 flex items-center gap-1.5 text-sm font-semibold text-[#111110]">
              <span className="min-w-0 break-words">{pr.title}</span>
              {pr.pr_url && (
                <a href={pr.pr_url} target="_blank" rel="noreferrer" className="shrink-0 text-[#8a877f] hover:text-[#111110]">
                  <ExternalLink className="h-3.5 w-3.5" />
                </a>
              )}
            </div>

            {shortText && (
              <p className="mt-1.5 text-xs leading-relaxed text-[#57554e]">
                {fullOpen ? pr.review_summary : shortText}
                {hasMoreText && (
                  <button
                    type="button"
                    onClick={() => setExpandedNotes((prev) => ({ ...prev, [pr.id]: !prev[pr.id] }))}
                    className="ml-1.5 font-medium text-[#111110] underline decoration-[#d4d1c7] underline-offset-2"
                  >
                    {fullOpen ? 'Less' : 'Full review'}
                  </button>
                )}
              </p>
            )}

            <div className="mt-3 flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={() => void togglePRDiff(pr.id)}
                className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
              >
                <Code2 className="h-3 w-3" />
                {expandedDiff[pr.id] ? 'Hide Diff' : 'Inspect Diff'}
              </button>
              {!readOnly && (
                <button
                  type="button"
                  disabled={busy !== null}
                  onClick={() =>
                    void handoffToOrca(`orca-pr-${pr.id}`, {
                      kind: 'pr',
                      id: pr.id,
                      repo_name: pr.repo_name,
                      app_name: prApp,
                      pr_number: pr.pr_number,
                    })
                  }
                  className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                >
                  {busy === `orca-pr-${pr.id}` ? 'Opening…' : inOrca ? 'Continue in Orca' : 'Open in Orca'}
                  <ExternalLink className="h-3 w-3" />
                </button>
              )}
              <span className="text-[11px] text-[#8a877f]">
                {pr.files_changed} file{pr.files_changed === 1 ? '' : 's'} · {pr.lines_changed} lines
              </span>
            </div>
          </div>

          {!readOnly && (
            <div className="flex shrink-0 flex-row gap-1.5 sm:flex-col">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction(`merge-${pr.id}`, async () => {
                    await api.approveAndMergePR(pr.id);
                    return `Approved & shipped ${productName} PR #${pr.pr_number}.`;
                  })
                }
                className="inline-flex whitespace-nowrap items-center justify-center gap-1.5 rounded-xl bg-[#111110] px-3.5 py-2 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
              >
                <CheckCircle2 className="h-3.5 w-3.5 text-[#d9481e]" />
                Approve &amp; Ship
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() =>
                  void runAction(`rereview-${pr.id}`, async () => {
                    await api.reviewSinglePR(pr.repo_name, pr.pr_number);
                    return `Re-ran adversarial review on PR #${pr.pr_number}.`;
                  })
                }
                className="inline-flex whitespace-nowrap items-center justify-center gap-1 rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-3 py-1.5 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110] disabled:opacity-50"
              >
                <RefreshCw className="h-3 w-3" />
                Re-Review
              </button>
            </div>
          )}
        </div>

        {expandedDiff[pr.id] && (
          <div className="mt-3 overflow-x-auto rounded-xl border border-[#e5e3dc] bg-[#161614] p-3 font-mono-code text-[11px] leading-relaxed text-[#f4f3ee]">
            {expandedDiff[pr.id]?.loading ? (
              <div className="text-[#a8a69e]">Loading diff from GitHub…</div>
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
      </article>
    );
  };

  return (
    <div className="mx-auto max-w-5xl space-y-5 pb-16">
      {/* Compact Header (keeps mobile first card above the fold!) */}
      <div className="flex flex-wrap items-end justify-between gap-3 border-b border-[#e5e3dc] pb-4">
        <div className="min-w-0">
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Human Reviews &amp; Shipped Outputs
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-[-0.02em] text-[#111110]">Review</h1>
        </div>

        {!readOnly && (
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setShowJiraPanel((v) => !v)}
              className="inline-flex items-center gap-1.5 rounded-xl border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] transition hover:border-[#111110]"
            >
              <Ticket className="h-3.5 w-3.5 text-[#57554e]" />
              Jira
              {jiraTickets.length > 0 && <span className="tabular-nums text-[#8a877f]">({jiraTickets.length})</span>}
              {jiraStatus?.connected && <span className="h-1.5 w-1.5 rounded-full bg-[#0e6b44]" />}
            </button>
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                void runAction('tick', async () => {
                  const res = await api.triggerFactoryTick('');
                  const r = res.report;
                  return `Synced GitHub · ${(r.prs_reconciled?.length ?? 0)} reconciled · ${r.ai_ready_queued.length} queued.`;
                })
              }
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#111110] px-3.5 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28] disabled:opacity-50"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${busy === 'tick' ? 'animate-spin' : ''}`} />
              Sync
            </button>
          </div>
        )}
      </div>

      {/* Clean 2-Line Navigation: 3-Tab Segmented Control + Full Product Name Filter Chips */}
      <div className="flex flex-col gap-2.5">
        <div className="grid w-full grid-cols-3 rounded-xl border border-[#e5e3dc] bg-[#f4f3ee] p-1 sm:inline-flex sm:w-fit">
          {(
            [
              ['ship', 'Ready to Ship', 'Ship', shipCount],
              ['backlog', 'Backlog & Jira', 'Backlog', backlogCount],
              ['sessions', 'Session Reviews', 'Sessions', reviewSessions.length],
            ] as const
          ).map(([key, label, mobileLabel, count]) => {
            const active = subTab === key;
            return (
              <button
                key={key}
                type="button"
                onClick={() => setSubTab(key)}
                className={`flex items-center justify-center gap-1.5 whitespace-nowrap rounded-lg px-2 py-1.5 text-xs font-medium transition sm:px-3.5 ${
                  active
                    ? 'bg-white text-[#111110] shadow-[0_1px_2px_rgba(17,17,16,0.06)]'
                    : 'text-[#57554e] hover:text-[#111110]'
                }`}
              >
                <span className="sm:hidden">{mobileLabel}</span>
                <span className="hidden sm:inline">{label}</span>
                {count > 0 && (
                  <span
                    className={`rounded-full px-1.5 py-0.2 text-[10px] font-semibold tabular-nums ${
                      active ? 'bg-[#111110] text-white' : 'bg-[#e5e3dc] text-[#57554e]'
                    }`}
                  >
                    {count}
                  </span>
                )}
              </button>
            );
          })}
        </div>

        {/* Product Name Filter Chips — wraps cleanly on desktop, horizontal scroll on mobile */}
        {productChips.length > 0 && (
          <div className="no-scrollbar flex items-center gap-1.5 overflow-x-auto pb-0.5 sm:flex-wrap sm:overflow-visible">
            <button
              type="button"
              onClick={() => setSelectedApp('')}
              className={`shrink-0 whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-medium transition ${
                selectedApp === ''
                  ? 'bg-[#111110] text-white'
                  : 'border border-[#e5e3dc] bg-white text-[#57554e] hover:text-[#111110]'
              }`}
            >
              All Products
            </button>
            {productChips.map((chip) => (
              <button
                key={chip.key}
                type="button"
                onClick={() => setSelectedApp(chip.key)}
                className={`shrink-0 whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-medium transition ${
                  selectedApp === chip.key
                    ? 'bg-[#111110] text-white'
                    : 'border border-[#e5e3dc] bg-white text-[#57554e] hover:text-[#111110]'
                }`}
              >
                {chip.label}
              </button>
            ))}
            <button
              type="button"
              onClick={() => setSelectedApp('__platform__')}
              className={`shrink-0 whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-medium transition ${
                selectedApp === '__platform__'
                  ? 'bg-[#111110] text-white'
                  : 'border border-[#e5e3dc] bg-white text-[#57554e] hover:text-[#111110]'
              }`}
            >
              Platform
            </button>
          </div>
        )}
      </div>

      {notice && (
        <div className="flex items-center justify-between gap-3 rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110]">
          <span className="min-w-0 truncate">{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="shrink-0 text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* Collapsible Jira Sync & Direct Ticket Intake Drawer */}
      {showJiraPanel && !readOnly && (
        <section className="space-y-3 rounded-2xl border border-[#e5e3dc] bg-white p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2 text-xs font-semibold text-[#111110]">
                <Ticket className="h-3.5 w-3.5 text-[#0e6b44]" />
                Jira → Autonomous Build Pipeline
                <span
                  className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                    jiraStatus?.connected ? 'bg-[#e7f4ee] text-[#0e6b44]' : 'bg-[#f4f3ee] text-[#57554e]'
                  }`}
                >
                  {jiraStatus?.connected ? jiraStatus.mode : 'Direct Import / Connect Orca Jira'}
                </span>
              </div>
              <p className="mt-0.5 text-[11px] text-[#57554e]">
                {jiraStatus?.detail || 'Import or sync Jira tickets and move them directly to ai-ready to launch GitHub PR builds.'}
              </p>
            </div>
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                void runAction('jira-sync', async () => {
                  const r = await api.syncJiraTickets();
                  return `Synced ${r.synced} Jira ticket(s) via ${r.mode}.`;
                })
              }
              className="inline-flex items-center gap-1.5 rounded-lg border border-[#111110] bg-white px-3 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f4f3ee] disabled:opacity-50"
            >
              <RefreshCw className="h-3 w-3" />
              {busy === 'jira-sync' ? 'Syncing…' : 'Sync Jira'}
            </button>
          </div>

          <div className="grid gap-2 rounded-xl border border-[#efede7] bg-[#faf9f6] p-3 sm:grid-cols-12">
            <input
              type="text"
              value={jiraKey}
              onChange={(e) => setJiraKey(e.target.value)}
              placeholder="Key (e.g. EXO-101)"
              className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 font-mono-code text-xs text-[#111110] sm:col-span-2"
            />
            <input
              type="text"
              value={jiraTitle}
              onChange={(e) => setJiraTitle(e.target.value)}
              placeholder="Ticket summary or goal"
              className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#111110] sm:col-span-4"
            />
            <select
              aria-label="Target repo for Jira ticket"
              value={jiraTargetRepo || realRepos[0]?.name || ''}
              onChange={(e) => setJiraTargetRepo(e.target.value)}
              className="rounded-lg border border-[#e5e3dc] bg-white px-2 py-1.5 text-xs text-[#111110] sm:col-span-3"
            >
              {realRepos.map((r) => (
                <option key={r.id} value={r.name}>
                  {r.name}
                </option>
              ))}
            </select>
            <select
              aria-label="Target product for Jira ticket"
              value={jiraTargetApp}
              onChange={(e) => setJiraTargetApp(e.target.value)}
              className="rounded-lg border border-[#e5e3dc] bg-white px-2 py-1.5 text-xs text-[#111110] sm:col-span-3"
            >
              <option value="">Platform / Any Product</option>
              {objectives.map((o) => (
                <option key={o.id} value={o.app_name}>
                  {o.display_name}
                </option>
              ))}
            </select>
            <div className="flex flex-wrap items-center justify-end gap-2 sm:col-span-12">
              <button
                type="button"
                disabled={busy !== null || !jiraKey.trim() || !jiraTitle.trim()}
                onClick={() =>
                  void runAction('jira-import', async () => {
                    const r = await api.importJiraTicket({
                      key: jiraKey.trim(),
                      title: jiraTitle.trim(),
                      repo_name: jiraTargetRepo || realRepos[0]?.name,
                      app_name: jiraTargetApp,
                      move_ai_ready: false,
                    });
                    setJiraKey('');
                    setJiraTitle('');
                    setSubTab('backlog');
                    return `Imported Jira ${r.ticket.key} into Backlog.`;
                  })
                }
                className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <Plus className="h-3 w-3" />
                Import Ticket
              </button>
              <button
                type="button"
                disabled={busy !== null || !jiraKey.trim() || !jiraTitle.trim()}
                onClick={() =>
                  void runAction('jira-import-air', async () => {
                    const r = await api.importJiraTicket({
                      key: jiraKey.trim(),
                      title: jiraTitle.trim(),
                      repo_name: jiraTargetRepo || realRepos[0]?.name,
                      app_name: jiraTargetApp,
                      move_ai_ready: true,
                    });
                    setJiraKey('');
                    setJiraTitle('');
                    setSubTab('backlog');
                    return `Moved Jira ${r.ticket.key} -> ai-ready${r.job ? ` (job ${r.job.id})` : ''}.`;
                  })
                }
                className="inline-flex items-center gap-1 rounded-lg bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
              >
                Import &amp; Move → ai-ready
                <ArrowRight className="h-3 w-3" />
              </button>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t border-[#efede7] pt-2.5 text-xs">
            <input
              type="text"
              value={jiraBaseURL}
              onChange={(e) => setJiraBaseURL(e.target.value)}
              placeholder="https://your-org.atlassian.net"
              className="min-w-[180px] flex-1 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-xs text-[#111110]"
            />
            <input
              type="text"
              value={jiraProjects}
              onChange={(e) => setJiraProjects(e.target.value)}
              placeholder="Project keys (e.g. EXO, SUB)"
              className="w-44 rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 font-mono-code text-xs text-[#111110]"
            />
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                void runAction('jira-cfg', async () => {
                  const keys = jiraProjects.split(',').map((s) => s.trim()).filter(Boolean);
                  await api.updateJiraConfig({
                    base_url: jiraBaseURL.trim(),
                    project_keys: keys,
                    default_repo: jiraTargetRepo || realRepos[0]?.name || '',
                    mirror_to_github: true,
                  });
                  return 'Saved Jira workflow settings.';
                })
              }
              className="rounded-lg bg-[#111110] px-2.5 py-1 text-xs font-medium text-white hover:bg-[#2a2a28]"
            >
              Save Config
            </button>
          </div>
        </section>
      )}

      {/* TAB 1: READY TO SHIP (Feature PRs first, Maintenance/Deps neatly collapsible, Active Incidents) */}
      {subTab === 'ship' && (
        <div className="space-y-4">
          {shipCount === 0 && (
            <div className="rounded-2xl border border-[#e5e3dc] bg-white p-10 text-center">
              <ShieldCheck className="mx-auto h-8 w-8 text-[#0e6b44]" />
              <h2 className="mt-3 text-base font-semibold text-[#111110]">All deliverables reviewed</h2>
              <p className="mx-auto mt-1 max-w-md text-xs text-[#57554e]">
                No pull requests or production alerts need approval right now. Check <strong>Backlog &amp; Jira</strong> to approve the next autonomous builds.
              </p>
            </div>
          )}

          {/* Active Production Incidents (only shown if open) */}
          {openIncidents.length > 0 && (
            <section className="space-y-2.5">
              <h2 className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-[#b42318]">
                <AlertTriangle className="h-3.5 w-3.5" />
                Active Production Alerts ({openIncidents.length})
              </h2>
              {openIncidents.map((inc) => (
                <div key={inc.id} className="rounded-2xl border border-[#f6c5c2] bg-white p-4">
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="rounded bg-[#b42318] px-1.5 py-0.5 text-[10px] font-bold text-white">
                          {inc.severity}
                        </span>
                        <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                          {productDisplayName(inc.app_name, objectives, inc.service_name)}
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
                              void runAction(`tri-${inc.id}`, async () => {
                                const r = await api.triageSREIncident(inc.id, true);
                                return r.incident.github_issue_number
                                  ? `Opened incident ticket #${r.incident.github_issue_number}.`
                                  : `Triaged alert ${inc.id}.`;
                              })
                            }
                            className="rounded-xl bg-[#111110] px-3 py-1.5 text-xs font-medium text-white"
                          >
                            Raise Ticket
                          </button>
                        )}
                        <button
                          type="button"
                          disabled={busy !== null}
                          onClick={() =>
                            void runAction(`res-${inc.id}`, async () => {
                              await api.resolveSREIncident(inc.id);
                              return `Resolved alert ${inc.id}.`;
                            })
                          }
                          className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-3 py-1.5 text-xs font-medium text-[#57554e]"
                        >
                          Resolve
                        </button>
                      </div>
                    )}
                  </div>
                </div>
              ))}
            </section>
          )}

          {/* Product Feature Pull Requests */}
          {productPRs.length > 0 && (
            <section className="space-y-3">
              <h2 className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-[#8a877f]">
                <GitPullRequest className="h-3.5 w-3.5 text-[#d9481e]" />
                Product Deliverables ({productPRs.length})
              </h2>
              <div className="space-y-2.5">{productPRs.map(renderPRCard)}</div>
            </section>
          )}

          {/* Collapsible Maintenance & Dependency Updates (Dependabot/Renovate cleanly separated!) */}
          {maintenancePRs.length > 0 && (
            <section className="rounded-2xl border border-[#e5e3dc] bg-[#f7f6f1] p-4">
              <button
                type="button"
                onClick={() => setShowDeps((v) => !v)}
                className="flex w-full items-center justify-between gap-2 text-left"
              >
                <div className="flex items-center gap-2">
                  <Package className="h-4 w-4 text-[#57554e]" />
                  <div>
                    <div className="text-xs font-semibold text-[#111110]">
                      Maintenance &amp; Dependency Updates ({maintenancePRs.length})
                    </div>
                    <div className="text-[11px] text-[#57554e]">
                      Automated dependency bumps kept separate from product feature reviews.
                    </div>
                  </div>
                </div>
                <span className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#57554e]">
                  {showDeps ? 'Hide' : 'Review'}
                  {showDeps ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                </span>
              </button>
              {showDeps && <div className="mt-3 space-y-2.5">{maintenancePRs.map(renderPRCard)}</div>}
            </section>
          )}

          {/* Live Session Command Guard Approvals */}
          {guardApprovals.length > 0 && (
            <section className="space-y-2.5">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-[#8a877f]">
                Live Session Approvals ({guardApprovals.length})
              </h2>
              {guardApprovals.map((ap) => (
                <div key={ap.id} className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[#e5e3dc] bg-white p-4">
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
                      Inspect live run
                    </button>
                  </div>
                  {!readOnly && (
                    <div className="flex shrink-0 gap-2">
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          void runAction(`ap-ok-${ap.id}`, async () => {
                            await api.resolveApproval(ap.id, 'approved');
                            return `Approved ${ap.summary}`;
                          })
                        }
                        className="inline-flex items-center gap-1 rounded-xl bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white"
                      >
                        <CheckCircle2 className="h-3.5 w-3.5" />
                        Approve
                      </button>
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          void runAction(`ap-no-${ap.id}`, async () => {
                            await api.resolveApproval(ap.id, 'denied');
                            return `Denied ${ap.summary}`;
                          })
                        }
                        className="inline-flex items-center gap-1 rounded-xl border border-[#e5e3dc] bg-white px-3 py-1.5 text-xs font-medium text-[#b42318]"
                      >
                        <XCircle className="h-3.5 w-3.5" />
                        Deny
                      </button>
                    </div>
                  )}
                </div>
              ))}
            </section>
          )}
        </div>
      )}

      {/* TAB 2: BACKLOG & JIRA -> AUTONOMOUS BUILD QUEUE */}
      {subTab === 'backlog' && (
        <div className="space-y-4">
          {/* Active AI-Ready & Picked-Up Builds (shows full issue -> ai-ready -> worker -> PR lifecycle!) */}
          {(activeWorkerJobs.length > 0 || aiReadyIssues.length > 0) && (
            <section className="overflow-hidden rounded-2xl border border-[#b7e2cd] bg-white">
              <div className="flex items-center justify-between border-b border-[#e7f4ee] bg-[#e7f4ee]/50 px-4 py-2.5 text-xs font-semibold text-[#0e6b44]">
                <span>AI-Ready &amp; Active Builds ({activeWorkerJobs.length + aiReadyIssues.length})</span>
                <span className="text-[10px] font-medium">Picked up automatically by df worker</span>
              </div>
              <div className="divide-y divide-[#efede7]">
                {activeWorkerJobs.map((j) => (
                  <div key={j.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5 text-xs">
                        <span className="rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold uppercase text-[#0e6b44]">
                          {j.status}
                        </span>
                        <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                          {productDisplayName(j.app_name, objectives, j.repo_name)}
                        </span>
                        {j.github_issue_number ? (
                          <a
                            href={`https://github.com/${j.repo_name}/issues/${j.github_issue_number}`}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-0.5 font-mono-code text-[11px] text-[#57554e] hover:text-[#111110]"
                          >
                            #{j.github_issue_number}
                            <ExternalLink className="h-2.5 w-2.5" />
                          </a>
                        ) : null}
                      </div>
                      <div className="mt-1 text-sm font-medium text-[#111110]">{j.title}</div>
                      {j.result_summary && <p className="mt-0.5 text-[11px] text-[#57554e]">{j.result_summary}</p>}
                    </div>
                    {!readOnly && j.status === 'failed' && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          void runAction(`req-${j.id}`, async () => {
                            await api.requeueWorkerJob(j.id);
                            return `Re-queued job ${j.id} for immediate worker pickup.`;
                          })
                        }
                        className="shrink-0 whitespace-nowrap rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                      >
                        Retry
                      </button>
                    )}
                  </div>
                ))}
                {aiReadyIssues
                  .filter((iss) => !activeWorkerJobs.some((j) => j.repo_name === iss.repo_name && j.github_issue_number === iss.github_number))
                  .map((iss) => (
                    <div key={iss.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5 text-xs">
                          <span className="rounded-full bg-[#e7f4ee] px-2 py-0.5 text-[10px] font-semibold text-[#0e6b44]">
                            ai-ready
                          </span>
                          <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                            {productDisplayName(inferIssueApp(iss), objectives, iss.repo_name)}
                          </span>
                          <span className="font-mono-code text-[11px] text-[#8a877f]">#{iss.github_number}</span>
                        </div>
                        <div className="mt-1 text-sm font-medium text-[#111110]">{iss.title}</div>
                      </div>
                    </div>
                  ))}
              </div>
            </section>
          )}

          {jiraTickets.length > 0 && (
            <section className="overflow-hidden rounded-2xl border border-[#e5e3dc] bg-white">
              <div className="border-b border-[#efede7] px-4 py-3 text-xs font-semibold text-[#111110]">
                Jira Tickets ({jiraTickets.length})
              </div>
              <div className="divide-y divide-[#efede7]">
                {jiraTickets.map((tk) => (
                  <div key={tk.key} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5 text-xs">
                        <span className="rounded bg-[#eef4ff] px-1.5 py-0.5 font-mono-code text-[10px] font-semibold text-[#1d4ed8]">
                          Jira {tk.key}
                        </span>
                        <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                          {productDisplayName(tk.app_name, objectives, tk.repo_name)}
                        </span>
                        <span className="rounded-full bg-[#fef4e5] px-2 py-0.5 text-[10px] font-semibold uppercase text-[#9a5504]">
                          {tk.workflow_state.replace(/_/g, ' ')}
                        </span>
                        {tk.github_issue_number ? (
                          <a
                            href={tk.github_issue_url || '#'}
                            target="_blank"
                            rel="noreferrer"
                            className="font-mono-code text-[10px] text-[#57554e] hover:underline"
                          >
                            GH #{tk.github_issue_number}
                          </a>
                        ) : null}
                        {tk.pr_number ? (
                          <a
                            href={tk.pr_url || '#'}
                            target="_blank"
                            rel="noreferrer"
                            className="font-mono-code text-[10px] font-semibold text-[#0e6b44] hover:underline"
                          >
                            PR #{tk.pr_number}
                          </a>
                        ) : null}
                      </div>
                      <div className="mt-1 text-sm font-medium text-[#111110]">{tk.title}</div>
                    </div>
                    {!readOnly && (
                      <div className="flex shrink-0 items-center gap-1.5">
                        {tk.repo_name && (
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              void handoffToOrca(`orca-j-${tk.key}`, {
                                kind: tk.github_issue_number ? 'issue' : 'app',
                                repo_name: tk.repo_name,
                                app_name: tk.app_name || undefined,
                                issue_number: tk.github_issue_number || undefined,
                              })
                            }
                            className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#111110]"
                          >
                            Orca
                          </button>
                        )}
                        {tk.workflow_state === 'needs_human' && (
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              void runAction(`jira-air-${tk.key}`, async () => {
                                const r = await api.promoteJiraTicketAIReady(
                                  tk.key,
                                  tk.repo_name || realRepos[0]?.name,
                                  tk.app_name,
                                );
                                return `Moved Jira ${r.ticket.key} -> ai-ready (job ${r.job.id}).`;
                              })
                            }
                            className="inline-flex whitespace-nowrap items-center gap-1 rounded-xl bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
                          >
                            Move → ai-ready
                            <ArrowRight className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            </section>
          )}

          {backlogIssues.length === 0 && jiraTickets.length === 0 ? (
            <div className="rounded-2xl border border-[#e5e3dc] bg-white p-10 text-center">
              <ShieldCheck className="mx-auto h-8 w-8 text-[#0e6b44]" />
              <h2 className="mt-3 text-base font-semibold text-[#111110]">Backlog triage clear</h2>
              <p className="mx-auto mt-1 max-w-md text-xs text-[#57554e]">
                Use <strong>Self-Plan Next Cycle</strong> on Products or import a Jira key above to queue autonomous work.
              </p>
            </div>
          ) : backlogIssues.length > 0 ? (
            <section className="overflow-hidden rounded-2xl border border-[#e5e3dc] bg-white">
              <div className="border-b border-[#efede7] px-4 py-3 text-xs font-semibold text-[#111110]">
                Proposed &amp; Backlog Tickets ({backlogIssues.length})
              </div>
              <div className="divide-y divide-[#efede7]">
                {backlogIssues.map((iss) => {
                  const issApp = inferIssueApp(iss);
                  const productName = productDisplayName(issApp, objectives, iss.repo_name);
                  const inOrca = hasOrcaIssue(iss.github_number);
                  return (
                    <div key={iss.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5 text-xs">
                          <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] font-semibold text-[#111110]">
                            {productName}
                          </span>
                          <span className="font-mono-code text-[11px] text-[#8a877f]">#{iss.github_number}</span>
                          {inOrca && (
                            <span className="rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                              In Orca
                            </span>
                          )}
                          {iss.html_url && (
                            <a href={iss.html_url} target="_blank" rel="noreferrer" className="text-[#8a877f] hover:text-[#111110]">
                              <ExternalLink className="h-3 w-3" />
                            </a>
                          )}
                        </div>
                        <div className="mt-1 text-sm font-medium text-[#111110]">{iss.title}</div>
                      </div>
                      {!readOnly && iss.github_number > 0 && (
                        <div className="flex shrink-0 items-center gap-1.5">
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              void handoffToOrca(`orca-iss-${iss.id}`, {
                                kind: 'issue',
                                id: iss.id,
                                repo_name: iss.repo_name,
                                app_name: issApp,
                                issue_number: iss.github_number,
                              })
                            }
                            className="rounded-xl border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
                          >
                            {inOrca ? 'Continue in Orca' : 'Orca'}
                          </button>
                          <button
                            type="button"
                            disabled={busy !== null}
                            onClick={() =>
                              void runAction(`air-${iss.id}`, async () => {
                                const r = await api.approveIssueAIReady(iss.repo_name, iss.github_number);
                                return `Approved #${iss.github_number} for autonomous build (${r.job.id}).`;
                              })
                            }
                            className="inline-flex whitespace-nowrap items-center gap-1 rounded-xl bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
                          >
                            Approve &amp; Build
                            <ArrowRight className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </section>
          ) : null}
        </div>
      )}

      {/* TAB 3: DEDUPLICATED AUTOMATION CONTEXT SESSION REVIEWS */}
      {subTab === 'sessions' && (
        <AutomationSessionList
          sessions={reviewSessions}
          title="Deliveries & Audits Awaiting Review"
          subtitle="Inspect what the autonomous fleet planned, built, and verified — then approve delivery from desktop or mobile."
          showFilters={false}
          readOnly={readOnly}
          onRefresh={onRefresh}
          onNotice={setNotice}
        />
      )}
    </div>
  );
}
