import { Bot, ExternalLink, FolderGit2, RefreshCw, Rocket, Sparkles, Target } from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import { buildOrcaOrchestrationURL } from '../orca';
import type { FactoryProject, FactoryStatusResponse, PlannedTicketProposal } from '../types';

interface Props {
  projects: FactoryProject[];
  factory: FactoryStatusResponse | null;
  readOnly: boolean;
  onRefresh: () => void;
  onNewProject: () => void;
}

export function AppsGoalsView({ projects, factory, readOnly, onRefresh, onNewProject }: Props) {
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [repoFilter, setRepoFilter] = useState<string>('');
  const [proposals, setProposals] = useState<PlannedTicketProposal[]>([]);

  const realProjects = projects.filter((p) => !p.name.startsWith('org/'));
  const repoPathMap = new Map(realProjects.map((p) => [p.name, p.local_path || p.name]));
  const objectives = (factory?.objectives ?? []).filter((o) => !repoFilter || o.repo_name === repoFilter);
  const targetRepo = repoFilter || realProjects[0]?.name || '';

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
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[#e5e3dc] pb-5">
        <div>
          <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-[#8a877f]">
            Monorepo Apps & Objective Functions
          </p>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-[#111110]">Apps & Goals</h1>
          <p className="mt-1 text-sm text-[#57554e]">
            Standardized <code className="rounded bg-[#f4f3ee] px-1 py-0.5 text-xs">apps/*/objective.yaml</code> KPIs, SLO guardrails, and continuous Objective Planner proposals.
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

      {/* App Objective Cards */}
      {objectives.length === 0 ? (
        <div className="rounded-xl border border-dashed border-[#e5e3dc] bg-white p-8 text-center text-xs text-[#57554e]">
          No <code className="rounded bg-[#f4f3ee] px-1">apps/*/objective.yaml</code> manifests found for this filter yet. Add an objective manifest and click <strong>Scan</strong>.
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {objectives.map((obj) => {
            const pct =
              obj.north_star_target > 0
                ? Math.min(100, Math.round((obj.north_star_current / obj.north_star_target) * 100))
                : 0;
            return (
              <div key={obj.id} className="flex flex-col justify-between rounded-xl border border-[#e5e3dc] bg-white p-5">
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <Target className="h-4 w-4 text-[#d9481e]" />
                        <h2 className="text-base font-semibold text-[#111110]">{obj.display_name}</h2>
                        <span className="rounded bg-[#f4f3ee] px-1.5 py-0.5 font-mono-code text-[10px] text-[#57554e]">
                          {obj.portfolio_weight}% weight
                        </span>
                      </div>
                      <div className="mt-0.5 font-mono-code text-[11px] text-[#8a877f]">
                        {obj.repo_name} · {obj.manifest_path}
                      </div>
                    </div>
                    <div className="text-right">
                      <div className="text-[10px] font-semibold uppercase text-[#8a877f]">KPI Gap</div>
                      <div className="text-lg font-semibold tabular-nums text-[#d9481e]">{obj.gap_score}</div>
                    </div>
                  </div>

                  <p className="mt-2.5 text-xs leading-relaxed text-[#57554e]">{obj.mission}</p>

                  {obj.north_star_metric && (
                    <div className="mt-4 rounded-lg bg-[#faf9f6] p-3 ring-1 ring-[#efede7]">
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
                    <div className="mt-3.5 space-y-1.5">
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
                </div>

                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[#efede7] pt-3 text-[11px] text-[#8a877f]">
                  <span>SLO p95 ≤ {obj.slo_guardrails.p95_latency_ms}ms · err ≤ {obj.slo_guardrails.error_rate_max_pct}%</span>
                  <div className="flex items-center gap-2">
                    <span className="font-mono-code">svc: {obj.observability.gcp_service || obj.app_name}</span>
                    <a
                      href={buildOrcaOrchestrationURL({
                        title: `${obj.display_name} (${obj.north_star_metric})`,
                        repoPathOrName: repoPathMap.get(obj.repo_name) || obj.repo_name,
                        objective: obj.mission,
                        prompt: `Work on ${obj.display_name} (${obj.manifest_path}). North Star: ${obj.north_star_metric} (${obj.north_star_current}${obj.north_star_unit} -> ${obj.north_star_target}${obj.north_star_unit}).`,
                      })}
                      className="inline-flex items-center gap-1 rounded border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 font-medium text-[#111110] hover:border-[#111110]"
                    >
                      Open in Orca
                      <ExternalLink className="h-2.5 w-2.5" />
                    </a>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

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

      {/* Compact Managed Repositories Strip */}
      <section className="rounded-xl border border-[#e5e3dc] bg-white p-5">
        <div className="flex items-center gap-2">
          <FolderGit2 className="h-4 w-4 text-[#111110]" />
          <h2 className="text-sm font-semibold text-[#111110]">Connected Repositories ({realProjects.length})</h2>
        </div>
        <div className="mt-3 divide-y divide-[#efede7]">
          {realProjects.map((p) => (
            <div key={p.id} className="flex flex-wrap items-center justify-between gap-3 py-3 text-xs">
              <div>
                <div className="font-semibold text-[#111110]">{p.display_name || p.name}</div>
                <div className="font-mono-code text-[11px] text-[#8a877f]">
                  {p.name} · {p.adr_accepted} ADRs · {p.open_issues} open issues · {p.guardrail_profile} guardrails
                </div>
              </div>
              {!readOnly && (
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      runAction(`sync-${p.id}`, async () => {
                        const r = await api.syncGitHubIssues(p.id);
                        return `Synced ${r.synced} GitHub issues from ${r.repo}.`;
                      })
                    }
                    className="rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
                  >
                    Sync GitHub
                  </button>
                  <button
                    type="button"
                    disabled={busy !== null}
                    onClick={() =>
                      runAction(`labels-${p.id}`, async () => {
                        const r = await api.initFactoryLabels(p.github_repo || p.name);
                        return `Initialized ${r.labels} factory labels on ${r.repo}.`;
                      })
                    }
                    className="rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1 text-[11px] font-medium text-[#57554e] hover:border-[#111110] hover:text-[#111110]"
                  >
                    Init Labels
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
