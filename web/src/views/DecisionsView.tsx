import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Code2,
  ExternalLink,
  FolderGit2,
  GitPullRequest,
  Layers,
  Play,
  Plus,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Ticket,
  XCircle,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { AutomationSessionList } from '../components/AutomationSessionList';
import type {
  Approval,
  FactoryProject,
  FactoryStatusResponse,
  OrcaRuntimeStatus,
  PRReview,
  ProjectIssue,
  Run,
} from '../types';

interface Props {
  factory: FactoryStatusResponse | null;
  orca?: OrcaRuntimeStatus | null;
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

function inferPRApp(pr: PRReview): string {
  if (pr.app_name) return pr.app_name;
  const apps = new Set<string>();
  for (const p of pr.touched_paths ?? []) {
    const clean = p.replace(/^\.\//, '');
    if (clean.startsWith('apps/')) {
      const seg = clean.slice('apps/'.length).split('/')[0];
      if (seg) apps.add(seg);
    }
  }
  return apps.size === 1 ? [...apps][0]! : '';
}

function inferIssueApp(iss: ProjectIssue): string {
  for (const l of iss.labels ?? []) {
    const low = l.toLowerCase().trim();
    if (low.startsWith('app:')) return low.slice(4).trim();
  }
  const m = iss.title.match(/^\[([a-z0-9_-]+)\]/i);
  if (m?.[1]) {
    const cand = m[1].toLowerCase();
    if (!['sre', 'growth', 'platform', 'product'].includes(cand)) return cand;
  }
  return '';
}

export function DecisionsView({ factory, orca, approvals, runs, projects, readOnly, onRefresh, onSelectRun }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedDiff, setExpandedDiff] = useState<Record<string, { diff: string; loading?: boolean; error?: string }>>({});
  const [selectedRepo, setSelectedRepo] = useState<string>('');
  const [selectedApp, setSelectedApp] = useState<string>('');
  const [showJiraPanel, setShowJiraPanel] = useState(false);
  const [jiraKey, setJiraKey] = useState('');
  const [jiraTitle, setJiraTitle] = useState('');
  const [jiraTargetRepo, setJiraTargetRepo] = useState('');
  const [jiraTargetApp, setJiraTargetApp] = useState('');
  const [jiraBaseURL, setJiraBaseURL] = useState('');
  const [jiraProjects, setJiraProjects] = useState('');
  const [jiraConfigLoaded, setJiraConfigLoaded] = useState(false);

  const realRepos = projects.filter((p) => p.name.includes('/') && !p.name.startsWith('org/'));
  const jiraStatus = factory?.jira_status;
  const jiraConfig = factory?.jira_config;
  if (jiraConfig && !jiraConfigLoaded) {
    setJiraBaseURL(jiraConfig.base_url || '');
    setJiraProjects((jiraConfig.project_keys ?? []).join(', '));
    setJiraTargetRepo(jiraConfig.default_repo || realRepos[0]?.name || '');
    setJiraConfigLoaded(true);
  }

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

  // Unfiltered totals per repo for crisp selector pills
  const allEscalatedPRs = (factory?.pr_reviews ?? []).filter(
    (pr) => pr.state === 'escalated_human' || pr.state === 'pending_review',
  );
  const allNeedsHuman = factory?.needs_human_issues ?? [];
  const allJiraTickets = factory?.jira_tickets ?? [];
  const allOpenIncidents = (factory?.incidents ?? []).filter((i) => i.status !== 'resolved');

  const countForRepo = (repoName: string) =>
    allEscalatedPRs.filter((p) => p.repo_name === repoName).length +
    allNeedsHuman.filter((i) => i.repo_name === repoName).length +
    allJiraTickets.filter((j) => j.repo_name === repoName && j.workflow_state === 'needs_human').length +
    allOpenIncidents.filter((i) => i.repo_name === repoName).length;

  // App Workspaces discovered for the selected repo (or all repos)
  const appsInScope = Array.from(
    new Set([
      ...(factory?.objectives ?? [])
        .filter((o) => !selectedRepo || o.repo_name === selectedRepo)
        .map((o) => o.app_name),
      ...allEscalatedPRs
        .filter((p) => !selectedRepo || p.repo_name === selectedRepo)
        .map(inferPRApp)
        .filter(Boolean),
      ...allNeedsHuman
        .filter((i) => !selectedRepo || i.repo_name === selectedRepo)
        .map(inferIssueApp)
        .filter(Boolean),
    ]),
  ).sort();

  const matchesScope = (repoName: string, appName: string) => {
    if (selectedRepo && repoName !== selectedRepo) return false;
    if (selectedApp === '__root__') return appName === '';
    if (selectedApp && appName !== selectedApp) return false;
    return true;
  };

  const escalatedPRs = allEscalatedPRs.filter((pr) => matchesScope(pr.repo_name, inferPRApp(pr)));
  const needsHumanIssues = allNeedsHuman.filter((iss) => matchesScope(iss.repo_name, inferIssueApp(iss)));
  const scopedJiraTickets = allJiraTickets.filter((tk) =>
    matchesScope(tk.repo_name || '', tk.app_name || '') || (!selectedRepo && !selectedApp),
  );
  const jiraNeedsHuman = scopedJiraTickets.filter((tk) => tk.workflow_state === 'needs_human');
  const openIncidents = allOpenIncidents.filter((inc) => matchesScope(inc.repo_name, inc.app_name));
  const sessionsAwaitingReview = (factory?.automation_sessions ?? []).filter(
    (s) => s.delivery_status === 'awaiting_review' && matchesScope(s.repo_name, s.app_name ?? ''),
  );
  const pendingGuardApprovals = approvals.filter((a) => a.status === 'pending' && a.kind !== 'pr_merge');
  const activeAgents = runs.filter((r) => r.state === 'working' || r.state === 'starting').length + (factory?.funnel.active_jobs ?? 0);
  const totalDecisions =
    escalatedPRs.length +
    needsHumanIssues.length +
    jiraNeedsHuman.length +
    openIncidents.length +
    pendingGuardApprovals.length +
    sessionsAwaitingReview.length;

  const orcaWorkspaces = orca?.workspaces ?? [];
  const hasOrcaPRWorkspace = (prNumber: number) =>
    orcaWorkspaces.some((w) => !w.is_archived && w.linked_pr === prNumber);
  const hasOrcaIssueWorkspace = (issueNumber: number) =>
    orcaWorkspaces.some((w) => !w.is_archived && w.linked_issue === issueNumber);

  return (
    <div className="mx-auto max-w-5xl space-y-6 pb-16">
      {/* Calm Editorial Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Human-in-the-Loop Action Queue · Synced With GitHub & Orca
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-[#111110]">Decisions</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Focus tasks by repository and app workspace, approve <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">needs-human</code> tickets into{' '}
            <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">ai-ready</code>, or continue any PR/ticket thread directly in Orca.
          </p>
        </div>

        {!readOnly && (
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => setShowJiraPanel((v) => !v)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-[#e5e3dc] bg-white px-3 py-2 text-xs font-medium text-[#111110] transition hover:border-[#111110]"
            >
              <Ticket className="h-3.5 w-3.5 text-[#0e6b44]" />
              Jira ({scopedJiraTickets.length})
              <span
                className={`h-1.5 w-1.5 rounded-full ${jiraStatus?.connected ? 'bg-[#0e6b44]' : 'bg-[#d9481e]'}`}
              />
            </button>
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                runAction('tick', async () => {
                  const res = await api.triggerFactoryTick(selectedRepo);
                  const r = res.report;
                  const recCount = (r.prs_reconciled?.length ?? 0) + (r.issues_reconciled ?? 0);
                  return `GitHub sync complete · ${recCount} closed/merged reconciled · ${r.ai_ready_queued.length} queued · ${r.prs_auto_merged.length} auto-merged · ${r.prs_escalated.length} escalated.`;
                })
              }
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#111110] px-3.5 py-2 text-xs font-medium text-[#faf9f6] transition hover:bg-[#2a2a28] disabled:opacity-50"
            >
              <Play className="h-3.5 w-3.5 text-[#d9481e]" />
              {busy === 'tick' ? 'Syncing GitHub…' : selectedRepo ? `Sync ${selectedRepo.split('/')[1]}` : 'Sync GitHub & Loop'}
            </button>
          </div>
        )}
      </div>

      {/* Repo & Per-App Workspace Focus Bar */}
      {realRepos.length > 0 && (
        <div className="space-y-2 rounded-xl border border-[#e5e3dc] bg-white p-3.5">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="mr-1 inline-flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">
              <FolderGit2 className="h-3.5 w-3.5" />
              Repo
            </span>
            <button
              type="button"
              onClick={() => {
                setSelectedRepo('');
                setSelectedApp('');
              }}
              className={`rounded-md px-2.5 py-1 text-xs font-medium transition ${
                selectedRepo === ''
                  ? 'bg-[#111110] text-white'
                  : 'bg-[#f4f3ee] text-[#57554e] hover:text-[#111110]'
              }`}
            >
              All Repos ({allEscalatedPRs.length + allNeedsHuman.length + allOpenIncidents.length})
            </button>
            {realRepos.map((r) => (
              <button
                key={r.id}
                type="button"
                onClick={() => {
                  setSelectedRepo(r.name);
                  setSelectedApp('');
                }}
                className={`rounded-md px-2.5 py-1 text-xs font-medium transition ${
                  selectedRepo === r.name
                    ? 'bg-[#111110] text-white'
                    : 'bg-[#f4f3ee] text-[#57554e] hover:text-[#111110]'
                }`}
              >
                {r.name} ({countForRepo(r.name)})
              </button>
            ))}
          </div>

          {appsInScope.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 border-t border-[#efede7] pt-2">
              <span className="mr-1 inline-flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wider text-[#8a877f]">
                <Layers className="h-3.5 w-3.5" />
                App Workspace
              </span>
              <button
                type="button"
                onClick={() => setSelectedApp('')}
                className={`rounded-md px-2 py-0.5 text-[11px] font-medium transition ${
                  selectedApp === ''
                    ? 'bg-[#d9481e] text-white'
                    : 'border border-[#e5e3dc] bg-[#faf9f6] text-[#57554e] hover:text-[#111110]'
                }`}
              >
                All Apps
              </button>
              {appsInScope.map((app) => (
                <button
                  key={app}
                  type="button"
                  onClick={() => setSelectedApp(app)}
                  className={`rounded-md px-2 py-0.5 font-mono-code text-[11px] font-medium transition ${
                    selectedApp === app
                      ? 'bg-[#d9481e] text-white'
                      : 'border border-[#e5e3dc] bg-[#faf9f6] text-[#57554e] hover:text-[#111110]'
                  }`}
                >
                  apps/{app}
                </button>
              ))}
              <button
                type="button"
                onClick={() => setSelectedApp('__root__')}
                className={`rounded-md px-2 py-0.5 text-[11px] font-medium transition ${
                  selectedApp === '__root__'
                    ? 'bg-[#d9481e] text-white'
                    : 'border border-[#e5e3dc] bg-[#faf9f6] text-[#57554e] hover:text-[#111110]'
                }`}
              >
                Repo-wide
              </button>
            </div>
          )}
        </div>
      )}

      {notice && (
        <div className="flex items-center justify-between rounded-xl border border-[#e5e3dc] bg-white px-4 py-2.5 text-xs text-[#111110]">
          <span>{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="text-[#8a877f] hover:text-[#111110]">
            Dismiss
          </button>
        </div>
      )}

      {/* Collapsible Jira Bridge Sync & Direct Ticket Intake Panel */}
      {showJiraPanel && !readOnly && (
        <section className="space-y-3 rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="flex items-center gap-2 text-xs font-semibold text-[#111110]">
                <Ticket className="h-3.5 w-3.5 text-[#0e6b44]" />
                Jira → GitHub PR Workflow
                <span
                  className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                    jiraStatus?.connected
                      ? 'bg-[#e7f4ee] text-[#0e6b44]'
                      : 'bg-[#fef4e5] text-[#9a5504]'
                  }`}
                >
                  {jiraStatus?.connected ? jiraStatus.mode : 'Manual / Connect Orca Jira'}
                </span>
              </div>
              <p className="mt-0.5 text-[11px] text-[#57554e]">
                {jiraStatus?.detail || 'Move Jira tickets to ai-ready inside darkfactory to mirror them into GitHub Issues + PRs and queue autonomous workers.'}
              </p>
            </div>
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                runAction('jira-sync', async () => {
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

          {/* Quick Import / Intake Jira Ticket */}
          <div className="grid gap-2 rounded-lg border border-[#efede7] bg-[#faf9f6] p-3 sm:grid-cols-12">
            <input
              type="text"
              value={jiraKey}
              onChange={(e) => setJiraKey(e.target.value)}
              placeholder="Jira Key (e.g. EXO-101)"
              className="rounded-md border border-[#e5e3dc] bg-white px-2.5 py-1.5 font-mono-code text-xs text-[#111110] sm:col-span-2"
            />
            <input
              type="text"
              value={jiraTitle}
              onChange={(e) => setJiraTitle(e.target.value)}
              placeholder="Ticket summary / acceptance goal"
              className="rounded-md border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs text-[#111110] sm:col-span-4"
            />
            <select
              aria-label="Target repo for Jira ticket"
              value={jiraTargetRepo || selectedRepo || realRepos[0]?.name || ''}
              onChange={(e) => setJiraTargetRepo(e.target.value)}
              className="rounded-md border border-[#e5e3dc] bg-white px-2 py-1.5 text-xs text-[#111110] sm:col-span-3"
            >
              {realRepos.map((r) => (
                <option key={r.id} value={r.name}>
                  {r.name}
                </option>
              ))}
            </select>
            <input
              type="text"
              value={jiraTargetApp}
              onChange={(e) => setJiraTargetApp(e.target.value)}
              placeholder="app (optional)"
              className="rounded-md border border-[#e5e3dc] bg-white px-2 py-1.5 font-mono-code text-xs text-[#111110] sm:col-span-3"
            />
            <div className="flex flex-wrap items-center justify-end gap-2 sm:col-span-12">
              <button
                type="button"
                disabled={busy !== null || !jiraKey.trim() || !jiraTitle.trim()}
                onClick={() =>
                  runAction('jira-import', async () => {
                    const r = await api.importJiraTicket({
                      key: jiraKey.trim(),
                      title: jiraTitle.trim(),
                      repo_name: jiraTargetRepo || selectedRepo || realRepos[0]?.name,
                      app_name: jiraTargetApp.trim(),
                      move_ai_ready: false,
                    });
                    setJiraKey('');
                    setJiraTitle('');
                    return `Imported Jira ${r.ticket.key} into Decisions queue.`;
                  })
                }
                className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
              >
                <Plus className="h-3 w-3" />
                Import Ticket
              </button>
              <button
                type="button"
                disabled={busy !== null || !jiraKey.trim() || !jiraTitle.trim()}
                onClick={() =>
                  runAction('jira-import-air', async () => {
                    const r = await api.importJiraTicket({
                      key: jiraKey.trim(),
                      title: jiraTitle.trim(),
                      repo_name: jiraTargetRepo || selectedRepo || realRepos[0]?.name,
                      app_name: jiraTargetApp.trim(),
                      move_ai_ready: true,
                    });
                    setJiraKey('');
                    setJiraTitle('');
                    return `Imported Jira ${r.ticket.key} and moved -> ai-ready${r.job ? ` (job ${r.job.id})` : ''}.`;
                  })
                }
                className="inline-flex items-center gap-1 rounded-md bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
              >
                Import &amp; Move → ai-ready
                <ArrowRight className="h-3 w-3" />
              </button>
            </div>
          </div>

          {/* Compact Jira Site Settings */}
          <div className="flex flex-wrap items-center gap-2 border-t border-[#efede7] pt-2.5 text-xs">
            <input
              type="text"
              value={jiraBaseURL}
              onChange={(e) => setJiraBaseURL(e.target.value)}
              placeholder="https://your-org.atlassian.net"
              className="min-w-[200px] flex-1 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-xs text-[#111110]"
            />
            <input
              type="text"
              value={jiraProjects}
              onChange={(e) => setJiraProjects(e.target.value)}
              placeholder="Project keys (e.g. EXO, SUB)"
              className="w-44 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 font-mono-code text-xs text-[#111110]"
            />
            <button
              type="button"
              disabled={busy !== null}
              onClick={() =>
                runAction('jira-cfg', async () => {
                  const keys = jiraProjects
                    .split(',')
                    .map((s) => s.trim())
                    .filter(Boolean);
                  await api.updateJiraConfig({
                    base_url: jiraBaseURL.trim(),
                    project_keys: keys,
                    default_repo: jiraTargetRepo || realRepos[0]?.name || '',
                    mirror_to_github: true,
                  });
                  return 'Saved Jira workflow configuration.';
                })
              }
              className="rounded-md bg-[#111110] px-2.5 py-1 text-xs font-medium text-white hover:bg-[#2a2a28] disabled:opacity-50"
            >
              Save Jira Config
            </button>
          </div>
        </section>
      )}

      {/* 4-Metric Pulse Strip */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Needs Decision</div>
          <div className={`mt-1 text-2xl font-semibold tabular-nums ${totalDecisions > 0 ? 'text-[#d9481e]' : 'text-[#111110]'}`}>
            {totalDecisions}
          </div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">
            {escalatedPRs.length} PR · {needsHumanIssues.length} GH · {jiraNeedsHuman.length} Jira · {openIncidents.length} SRE
          </div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Active Agents</div>
          <div className="mt-1 text-2xl font-semibold tabular-nums text-[#111110]">{activeAgents}</div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">{factory?.funnel.queued_jobs ?? 0} queued jobs</div>
        </div>
        <div className="rounded-xl border border-[#e5e3dc] bg-white p-4">
          <div className="text-[11px] font-medium text-[#8a877f]">Orca Workspaces</div>
          <div className="mt-1 text-2xl font-semibold tabular-nums text-[#0e6b44]">
            {orcaWorkspaces.filter((w) => !w.is_main_worktree && !w.is_archived).length}
          </div>
          <div className="mt-0.5 text-[11px] text-[#57554e]">
            {orca?.runtime_ready ? 'Orca runtime connected' : 'Click Open in Orca to spin up'}
          </div>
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
      </div>

      {/* Empty Calm State */}
      {totalDecisions === 0 && (
        <div className="rounded-2xl border border-[#e5e3dc] bg-white p-10 text-center">
          <ShieldCheck className="mx-auto h-8 w-8 text-[#0e6b44]" />
          <h2 className="mt-3 text-base font-semibold text-[#111110]">Inbox clear for this scope</h2>
          <p className="mx-auto mt-1 max-w-md text-xs text-[#57554e]">
            No open PRs, <code className="rounded bg-[#f4f3ee] px-1">needs-human</code> tickets, or SRE incidents need your attention in this workspace.
          </p>
        </div>
      )}

      {/* 1. Escalated Medium / High-Risk PRs */}
      {escalatedPRs.length > 0 && (
        <section className="space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <GitPullRequest className="h-4 w-4 text-[#d9481e]" />
              Open Pull Requests Requiring Human Review ({escalatedPRs.length})
            </h2>
          </div>
          <div className="space-y-2.5">
            {escalatedPRs.map((pr) => {
              const prApp = inferPRApp(pr);
              const inOrca = hasOrcaPRWorkspace(pr.pr_number);
              return (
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
                        {prApp && (
                          <span className="rounded bg-[#fef4e5] px-1.5 py-0.5 font-mono-code text-[10px] font-medium text-[#9a5504]">
                            apps/{prApp}
                          </span>
                        )}
                        <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-[10px] text-[#57554e]">
                          CI: {pr.ci_status}
                        </span>
                        {inOrca && (
                          <span className="rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                            Thread active in Orca
                          </span>
                        )}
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
                            className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                            title="Spin up or continue this PR thread, diff tabs, and review findings inside Orca"
                          >
                            {busy === `orca-pr-${pr.id}`
                              ? 'Opening in Orca…'
                              : inOrca
                                ? 'Continue in Orca'
                                : 'Open in Orca'}
                            <ExternalLink className="h-3 w-3" />
                          </button>
                        )}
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
              );
            })}
          </div>
        </section>
      )}

      {/* 1b. Completed Automation Context Sessions Awaiting Review */}
      {sessionsAwaitingReview.length > 0 && (
        <AutomationSessionList
          sessions={sessionsAwaitingReview}
          title="Automation Deliveries Awaiting Review"
          subtitle="Inspect the exact context prompt, execution/verification log, and adversarial findings, then approve delivery or continue in Orca."
          showFilters={false}
          readOnly={readOnly}
          onRefresh={onRefresh}
          onNotice={setNotice}
        />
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

      {/* 3. Needs-Human Tickets -> Approve to ai-ready OR Continue in Orca */}
      {needsHumanIssues.length > 0 && (
        <section className="space-y-3">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <ShieldAlert className="h-4 w-4 text-[#d9481e]" />
            Tickets Awaiting Approval → <code className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-xs">ai-ready</code> ({needsHumanIssues.length})
          </h2>
          <div className="divide-y divide-[#efede7] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
            {needsHumanIssues.map((iss) => {
              const issApp = inferIssueApp(iss);
              const inOrca = hasOrcaIssueWorkspace(iss.github_number);
              return (
                <div key={iss.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2 text-xs text-[#8a877f]">
                      <span className="font-mono-code">{iss.repo_name}#{iss.github_number}</span>
                      {issApp && (
                        <span className="rounded bg-[#fef4e5] px-1.5 py-0.5 font-mono-code text-[10px] font-medium text-[#9a5504]">
                          apps/{issApp}
                        </span>
                      )}
                      {inOrca && (
                        <span className="rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                          In Orca
                        </span>
                      )}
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
                        className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                        title="Continue or spin up this ticket thread inside its App Workspace in Orca"
                      >
                        {busy === `orca-iss-${iss.id}`
                          ? 'Opening…'
                          : inOrca
                            ? 'Continue in Orca'
                            : 'Orca'}
                      </button>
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
              );
            })}
          </div>
        </section>
      )}

      {/* 3b. Jira Tickets -> Move directly to ai-ready & mirror into GitHub PR workflow */}
      {scopedJiraTickets.length > 0 && (
        <section className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
              <Ticket className="h-4 w-4 text-[#0e6b44]" />
              Jira Tickets → <code className="rounded bg-[#f4f3ee] px-1.5 py-0.5 text-xs">ai-ready</code> &amp; GitHub PR Pipeline ({scopedJiraTickets.length})
            </h2>
          </div>
          <div className="divide-y divide-[#efede7] overflow-hidden rounded-xl border border-[#e5e3dc] bg-white">
            {scopedJiraTickets.map((tk) => (
              <div key={tk.key} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5 text-xs text-[#8a877f]">
                    <span className="rounded bg-[#eef4ff] px-1.5 py-0.5 font-mono-code text-[10px] font-semibold text-[#1d4ed8]">
                      Jira {tk.key}
                    </span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase ${
                        tk.workflow_state === 'delivered'
                          ? 'bg-[#e7f4ee] text-[#0e6b44]'
                          : tk.workflow_state === 'needs_human'
                            ? 'bg-[#fef4e5] text-[#9a5504]'
                            : 'bg-[#f4f3ee] text-[#111110]'
                      }`}
                    >
                      {tk.workflow_state.replace(/_/g, ' ')}
                    </span>
                    {tk.repo_name && <span className="font-mono-code text-[11px]">{tk.repo_name}</span>}
                    {tk.app_name && (
                      <span className="rounded bg-[#fef4e5] px-1.5 py-0.5 font-mono-code text-[10px] font-medium text-[#9a5504]">
                        apps/{tk.app_name}
                      </span>
                    )}
                    {tk.github_issue_number ? (
                      <a
                        href={tk.github_issue_url || '#'}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-0.5 rounded bg-[#f4f3ee] px-1.5 py-0.5 font-mono-code text-[10px] text-[#111110] hover:underline"
                      >
                        GH #{tk.github_issue_number}
                        <ExternalLink className="h-2.5 w-2.5" />
                      </a>
                    ) : null}
                    {tk.pr_number ? (
                      <a
                        href={tk.pr_url || '#'}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-0.5 rounded bg-[#e7f4ee] px-1.5 py-0.5 font-mono-code text-[10px] font-semibold text-[#0e6b44] hover:underline"
                      >
                        PR #{tk.pr_number}
                        <ExternalLink className="h-2.5 w-2.5" />
                      </a>
                    ) : null}
                    {tk.html_url && (
                      <a href={tk.html_url} target="_blank" rel="noreferrer" className="hover:text-[#111110]">
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    )}
                  </div>
                  <div className="mt-0.5 text-sm font-medium text-[#111110]">{tk.title}</div>
                </div>

                {!readOnly && (
                  <div className="flex shrink-0 items-center gap-1.5">
                    {tk.repo_name && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          void handoffToOrca(`orca-jira-${tk.key}`, {
                            kind: tk.github_issue_number ? 'issue' : 'app',
                            repo_name: tk.repo_name,
                            app_name: tk.app_name || undefined,
                            issue_number: tk.github_issue_number || undefined,
                          })
                        }
                        className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-[11px] font-medium text-[#111110] hover:border-[#111110] disabled:opacity-50"
                      >
                        Orca
                      </button>
                    )}
                    {tk.workflow_state === 'needs_human' && (
                      <button
                        type="button"
                        disabled={busy !== null}
                        onClick={() =>
                          runAction(`jira-air-${tk.key}`, async () => {
                            const r = await api.promoteJiraTicketAIReady(
                              tk.key,
                              tk.repo_name || selectedRepo || realRepos[0]?.name,
                              tk.app_name,
                            );
                            return `Moved Jira ${r.ticket.key} -> ai-ready${r.ticket.github_issue_number ? ` (GitHub #${r.ticket.github_issue_number})` : ''} and queued job ${r.job.id}.`;
                          })
                        }
                        className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
                      >
                        {busy === `jira-air-${tk.key}` ? 'Moving…' : 'Move → ai-ready'}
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
