import {
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Clock,
  ExternalLink,
  FileText,
  GitBranch,
  GitPullRequest,
  Layers,
  MessageSquare,
  RotateCcw,
  Sparkles,
} from 'lucide-react';
import { useState } from 'react';
import { api } from '../api';
import type { AutomationSession } from '../types';

interface Props {
  sessions: AutomationSession[];
  title?: string;
  subtitle?: string;
  showFilters?: boolean;
  readOnly: boolean;
  onRefresh: () => void;
  onNotice?: (msg: string) => void;
}

const kindLabel: Record<string, string> = {
  worker_job: 'Worker Build',
  pr_review: 'PR Review',
  planner: 'Objective Plan',
  sre_triage: 'SRE Triage',
  orca_handoff: 'Orca Thread',
  pillar_audit: 'Pillar Audit',
};

const deliveryStyle = (status: string) => {
  switch (status) {
    case 'delivered':
      return 'bg-[#e7f4ee] text-[#0e6b44] border-[#b7e2cd]';
    case 'awaiting_review':
      return 'bg-[#fef4e5] text-[#9a5504] border-[#f4d7aa]';
    case 'changes_requested':
    case 'failed':
      return 'bg-[#fdeceb] text-[#b42318] border-[#f6c5c2]';
    default:
      return 'bg-[#f4f3ee] text-[#57554e] border-[#e5e3dc]';
  }
};

const stageDot = (stage: string) => {
  switch (stage) {
    case 'delivery':
    case 'human_review':
      return 'bg-[#0e6b44]';
    case 'adversarial_review':
    case 'orca_handoff':
      return 'bg-[#d9481e]';
    case 'error':
      return 'bg-[#b42318]';
    default:
      return 'bg-[#111110]';
  }
};

export function AutomationSessionList({
  sessions,
  title = 'Automation Context Sessions & Delivery Log',
  subtitle = 'Every automation records its context prompt, review findings, Orca workspace, and delivery status for desktop and mobile review.',
  showFilters = true,
  readOnly,
  onRefresh,
  onNotice,
}: Props) {
  const [filter, setFilter] = useState<'all' | 'awaiting_review' | 'in_progress' | 'delivered'>('all');
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [showContextId, setShowContextId] = useState<Record<string, boolean>>({});
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [busyId, setBusyId] = useState<string | null>(null);

  const filtered = sessions.filter((s) => {
    if (filter === 'all') return true;
    return s.delivery_status === filter;
  });

  const linkedIssueNumber = (sess: AutomationSession): number => {
    if (sess.issue_number && sess.issue_number > 0) return sess.issue_number;
    for (const art of sess.delivery_artifacts || []) {
      if (art.kind === 'issue') {
        const m = art.label.match(/#(\d+)$/);
        if (m) return Number(m[1]);
      }
    }
    return 0;
  };

  const handleReview = async (sess: AutomationSession, decision: 'delivered' | 'changes_requested', mergePR = false) => {
    setBusyId(`${sess.id}-${decision}`);
    try {
      const res = await api.reviewAutomationSession(sess.id, {
        decision,
        note: notes[sess.id] || '',
        merge_pr: mergePR,
      });
      onNotice?.(
        decision === 'delivered'
          ? res.closed_issue_number && res.closed_issue_number > 0
            ? `Marked "${res.session.title}" delivered and closed GitHub issue #${res.closed_issue_number}.`
            : `Marked "${res.session.title}" reviewed & delivered.`
          : `Requested changes on "${res.session.title}".`,
      );
      setNotes((prev) => ({ ...prev, [sess.id]: '' }));
      onRefresh();
    } catch (e) {
      onNotice?.(`Error: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleOrca = async (sess: AutomationSession) => {
    setBusyId(`${sess.id}-orca`);
    try {
      const kind = sess.pr_number ? 'pr' : sess.issue_number ? 'issue' : 'app';
      const res = await api.orcaHandoff({
        kind,
        id: sess.pr_review_id || undefined,
        repo_name: sess.repo_name,
        app_name: sess.app_name || undefined,
        pr_number: sess.pr_number || undefined,
        issue_number: sess.issue_number || undefined,
      });
      if (!res.ok && res.fallback_deeplink) {
        window.location.href = res.fallback_deeplink;
      }
      onNotice?.(res.message || `Opened session in Orca (${res.action}).`);
      onRefresh();
    } catch (e) {
      onNotice?.(`Error: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <section className="rounded-xl border border-[#e5e3dc] bg-white p-4 sm:p-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="flex items-center gap-2 text-sm font-semibold text-[#111110]">
            <Sparkles className="h-4 w-4 text-[#d9481e]" />
            {title} ({filtered.length})
          </h2>
          {subtitle && <p className="mt-0.5 text-xs text-[#57554e]">{subtitle}</p>}
        </div>

        {showFilters && (
          <div className="flex flex-wrap gap-1">
            {(
              [
                ['all', `All (${sessions.length})`],
                ['awaiting_review', `Needs Review (${sessions.filter((s) => s.delivery_status === 'awaiting_review').length})`],
                ['in_progress', `Active (${sessions.filter((s) => s.delivery_status === 'in_progress').length})`],
                ['delivered', `Delivered (${sessions.filter((s) => s.delivery_status === 'delivered').length})`],
              ] as const
            ).map(([k, label]) => (
              <button
                key={k}
                type="button"
                onClick={() => setFilter(k)}
                className={`rounded-md px-2.5 py-1 text-[11px] font-medium transition ${
                  filter === k
                    ? 'bg-[#111110] text-white'
                    : 'bg-[#f4f3ee] text-[#57554e] hover:text-[#111110]'
                }`}
              >
                {label}
              </button>
            ))}
          </div>
        )}
      </div>

      {filtered.length === 0 ? (
        <p className="mt-4 rounded-lg border border-dashed border-[#e5e3dc] bg-[#faf9f6] p-4 text-xs text-[#57554e]">
          No automation context sessions in this filter yet. Every worker run, PR review, planner pitch, SRE triage, and Orca handoff automatically logs its reviewable session here.
        </p>
      ) : (
        <div className="mt-3 space-y-2.5">
          {filtered.map((sess) => {
            const expanded = expandedId === sess.id;
            const showPrompt = Boolean(showContextId[sess.id]);
            return (
              <div key={sess.id} className="overflow-hidden rounded-xl border border-[#e5e3dc] bg-[#faf9f6]/60">
                <button
                  type="button"
                  onClick={() => setExpandedId(expanded ? null : sess.id)}
                  className="flex w-full items-start justify-between gap-3 p-3.5 text-left transition hover:bg-white"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className={`rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase ${deliveryStyle(sess.delivery_status)}`}>
                        {sess.delivery_status.replace(/_/g, ' ')}
                      </span>
                      <span className="rounded bg-white px-1.5 py-0.5 text-[10px] font-medium text-[#57554e] ring-1 ring-[#e5e3dc]">
                        {kindLabel[sess.kind] || sess.kind}
                      </span>
                      <span className="font-mono-code text-[11px] text-[#8a877f]">{sess.repo_name}</span>
                      {sess.app_name && (
                        <span className="rounded bg-[#fef4e5] px-1.5 py-0.5 font-mono-code text-[10px] font-medium text-[#9a5504]">
                          apps/{sess.app_name}
                        </span>
                      )}
                      {sess.orca_workspace_id && (
                        <span className="inline-flex items-center gap-1 rounded bg-[#e7f4ee] px-1.5 py-0.5 text-[10px] font-medium text-[#0e6b44]">
                          <Layers className="h-2.5 w-2.5" />
                          Orca Linked
                        </span>
                      )}
                    </div>
                    <div className="mt-1 text-sm font-semibold text-[#111110]">{sess.title}</div>
                    {sess.delivery_summary && (
                      <p className="mt-0.5 line-clamp-2 text-xs text-[#57554e]">{sess.delivery_summary}</p>
                    )}
                    <div className="mt-1.5 flex flex-wrap items-center gap-2.5 text-[11px] text-[#8a877f]">
                      <span className="inline-flex items-center gap-1">
                        <Clock className="h-3 w-3" />
                        {new Date(sess.updated_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
                      </span>
                      <span>{sess.transcript.length} step{sess.transcript.length === 1 ? '' : 's'}</span>
                      {sess.runner && <span className="font-mono-code">{sess.runner}</span>}
                      {sess.reviewed_by && (
                        <span className="text-[#0e6b44]">
                          Reviewed by {sess.reviewed_by}
                        </span>
                      )}
                    </div>
                  </div>
                  <span className="mt-1 shrink-0 text-[#8a877f]">
                    {expanded ? <ChevronUp className="h-4 w-4" /> : <ChevronDown className="h-4 w-4" />}
                  </span>
                </button>

                {expanded && (
                  <div className="space-y-3 border-t border-[#e5e3dc] bg-white p-3.5 sm:p-4">
                    {/* Delivery Artifacts */}
                    {sess.delivery_artifacts.length > 0 && (
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                          Deliverables:
                        </span>
                        {sess.delivery_artifacts.map((art, idx) =>
                          art.url ? (
                            <a
                              key={idx}
                              href={art.url}
                              target="_blank"
                              rel="noreferrer"
                              className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 text-[11px] font-medium text-[#111110] hover:border-[#111110]"
                            >
                              {art.kind === 'pr' ? <GitPullRequest className="h-3 w-3 text-[#d9481e]" /> : <ExternalLink className="h-3 w-3" />}
                              {art.label}
                            </a>
                          ) : (
                            <span
                              key={idx}
                              className="inline-flex items-center gap-1 rounded-md border border-[#e5e3dc] bg-[#faf9f6] px-2 py-0.5 font-mono-code text-[10px] text-[#57554e]"
                            >
                              {art.kind === 'branch' ? <GitBranch className="h-3 w-3" /> : <Layers className="h-3 w-3" />}
                              {art.label}
                            </span>
                          ),
                        )}
                      </div>
                    )}

                    {/* Collapsible Seeded Context Prompt & Objective Snapshot */}
                    {(sess.context_prompt || sess.objective_snapshot) && (
                      <div className="rounded-lg border border-[#efede7] bg-[#faf9f6] p-2.5">
                        <button
                          type="button"
                          onClick={() =>
                            setShowContextId((prev) => ({ ...prev, [sess.id]: !prev[sess.id] }))
                          }
                          className="flex w-full items-center justify-between text-left text-[11px] font-semibold text-[#111110]"
                        >
                          <span className="inline-flex items-center gap-1.5">
                            <FileText className="h-3.5 w-3.5 text-[#8a877f]" />
                            Automation Context Prompt & Objective Guardrails
                          </span>
                          <span className="text-[10px] font-normal text-[#8a877f]">
                            {showPrompt ? 'Hide' : 'Inspect'}
                          </span>
                        </button>
                        {showPrompt && (
                          <div className="mt-2 space-y-2 border-t border-[#e5e3dc] pt-2">
                            {sess.context_prompt && (
                              <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words rounded bg-white p-2 font-mono-code text-[11px] text-[#111110] ring-1 ring-[#efede7]">
                                {sess.context_prompt}
                              </pre>
                            )}
                            {sess.objective_snapshot && (
                              <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-words rounded bg-white p-2 font-mono-code text-[11px] text-[#57554e] ring-1 ring-[#efede7]">
                                {sess.objective_snapshot}
                              </pre>
                            )}
                          </div>
                        )}
                      </div>
                    )}

                    {/* Chronological Execution -> Review -> Delivery Timeline */}
                    <div className="space-y-2">
                      <div className="text-[10px] font-semibold uppercase tracking-wider text-[#8a877f]">
                        Session Transcript & Delivery Trail
                      </div>
                      <div className="space-y-2 border-l-2 border-[#e5e3dc] pl-3">
                        {sess.transcript.map((entry, idx) => (
                          <div key={idx} className="relative text-xs">
                            <span
                              className={`absolute -left-[17px] top-1.5 h-2 w-2 rounded-full ${stageDot(entry.stage)}`}
                            />
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="font-semibold text-[#111110]">{entry.stage.replace(/_/g, ' ')}</span>
                              <span className="font-mono-code text-[10px] text-[#8a877f]">{entry.actor}</span>
                              <span className="text-[10px] text-[#8a877f]">
                                {new Date(entry.ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
                              </span>
                            </div>
                            <p className="mt-0.5 text-[#57554e]">{entry.summary}</p>
                            {entry.detail && (
                              <pre className="mt-1 max-h-44 overflow-auto whitespace-pre-wrap break-words rounded-md bg-[#faf9f6] p-2 font-mono-code text-[10px] text-[#57554e] ring-1 ring-[#efede7]">
                                {entry.detail}
                              </pre>
                            )}
                          </div>
                        ))}
                      </div>
                    </div>

                    {/* Mobile & Desktop Review / Delivery Sign-off Controls */}
                    {!readOnly && (
                      <div className="space-y-2 border-t border-[#efede7] pt-3">
                        <div className="flex items-center gap-2">
                          <MessageSquare className="h-3.5 w-3.5 shrink-0 text-[#8a877f]" />
                          <input
                            type="text"
                            value={notes[sess.id] ?? ''}
                            onChange={(e) => setNotes((prev) => ({ ...prev, [sess.id]: e.target.value }))}
                            placeholder="Add mobile/desktop review note (optional)…"
                            className="w-full rounded-lg border border-[#e5e3dc] bg-[#faf9f6] px-2.5 py-1.5 text-xs text-[#111110] focus:border-[#111110] focus:outline-none"
                          />
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                          {sess.delivery_status !== 'delivered' && (() => {
                            const issueNum = linkedIssueNumber(sess);
                            return (
                              <button
                                type="button"
                                disabled={busyId !== null}
                                onClick={() => void handleReview(sess, 'delivered', false)}
                                className="inline-flex items-center gap-1.5 rounded-lg bg-[#0e6b44] px-3 py-1.5 text-xs font-medium text-white hover:opacity-90 disabled:opacity-50"
                              >
                                <CheckCircle2 className="h-3.5 w-3.5" />
                                {busyId === `${sess.id}-delivered`
                                  ? issueNum > 0
                                    ? `Closing #${issueNum}…`
                                    : 'Saving…'
                                  : issueNum > 0
                                    ? `Approve, Mark Delivered & Close #${issueNum}`
                                    : 'Approve & Mark Delivered'}
                              </button>
                            );
                          })()}
                          {sess.delivery_status !== 'changes_requested' && sess.delivery_status !== 'delivered' && (
                            <button
                              type="button"
                              disabled={busyId !== null}
                              onClick={() => void handleReview(sess, 'changes_requested', false)}
                              className="inline-flex items-center gap-1 rounded-lg border border-[#e5e3dc] bg-white px-2.5 py-1.5 text-xs font-medium text-[#b42318] hover:border-[#b42318] disabled:opacity-50"
                            >
                              <RotateCcw className="h-3 w-3" />
                              Request Changes
                            </button>
                          )}
                          <button
                            type="button"
                            disabled={busyId !== null}
                            onClick={() => void handleOrca(sess)}
                            className="inline-flex items-center gap-1 rounded-lg border border-[#111110] bg-white px-2.5 py-1.5 text-xs font-medium text-[#111110] hover:bg-[#f4f3ee] disabled:opacity-50"
                          >
                            {busyId === `${sess.id}-orca` ? 'Opening…' : 'Continue in Orca'}
                            <ExternalLink className="h-3 w-3" />
                          </button>
                        </div>
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
