import type { AppObjective, AutomationSession, PRReview, ProjectIssue, Run } from '../types';

const ACRONYMS = new Set(['d1', 'd7', 'd30', 'pr', 'prs', 'kpi', 'slo', 'api', 'ai', 'sre', 'seo', 'ui', 'ux', 'ci', 'cd', 'gcp', 'iam', 'jwt', 'oauth', 'llm', 'mrr', 'arr']);

export function humanizeMetric(raw: string): string {
  const clean = (raw || '')
    .trim()
    .replace(/_pct$/i, '')
    .replace(/_usd$/i, '')
    .replace(/_ms$/i, '');
  if (!clean) return 'North Star';
  return clean
    .split(/[_\-\s]+/)
    .filter(Boolean)
    .map((word) => {
      const low = word.toLowerCase();
      if (ACRONYMS.has(low)) return low.toUpperCase();
      return low.charAt(0).toUpperCase() + low.slice(1);
    })
    .join(' ');
}

export function formatMetricValue(value: number, unit?: string): string {
  const num = Number.isInteger(value) ? String(value) : value.toFixed(1).replace(/\.0$/, '');
  const u = (unit || '').trim();
  if (!u) return num;
  if (u === '$' || u === '£' || u === '€') return `${u}${num}`;
  if (u === '%' || u === 'ms' || u === 's' || u === 'x') return `${num}${u}`;
  return `${num} ${u}`;
}

export function progressPercent(current: number, target: number): number {
  if (target <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round((current / target) * 100)));
}

export function productDisplayName(
  appName: string | undefined,
  objectives: AppObjective[],
  fallbackRepo?: string,
): string {
  const clean = (appName || '').trim().toLowerCase();
  if (clean) {
    const match = objectives.find((o) => o.app_name.toLowerCase() === clean);
    if (match?.display_name) return match.display_name;
    return humanizeMetric(clean);
  }
  if (fallbackRepo) {
    const parts = fallbackRepo.split('/');
    return parts[parts.length - 1] || fallbackRepo;
  }
  return 'Platform';
}

export function productInitials(name: string): string {
  const parts = name.trim().split(/[\s\-_]+/).filter(Boolean);
  if (parts.length >= 2) return (parts[0]![0]! + parts[1]![0]!).toUpperCase();
  return name.slice(0, 2).toUpperCase();
}

export function inferPRApp(pr: PRReview): string {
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

export function inferIssueApp(iss: ProjectIssue): string {
  for (const l of iss.labels ?? []) {
    const low = l.toLowerCase().trim();
    if (low.startsWith('app:')) return low.slice(4).trim();
  }
  const m = iss.title.match(/^\[([a-z0-9_-]+)\]/i);
  if (m?.[1]) {
    const cand = m[1].toLowerCase();
    if (!['sre', 'growth', 'platform', 'product', 'perf', 'security_auth', 'cost_billing'].includes(cand)) {
      return cand;
    }
  }
  return '';
}

export function isDependencyPR(pr: PRReview): boolean {
  const title = (pr.title || '').toLowerCase();
  const branch = (pr.branch || '').toLowerCase();
  return (
    title.startsWith('build(deps') ||
    title.startsWith('chore(deps') ||
    title.startsWith('bump ') ||
    branch.startsWith('dependabot/') ||
    branch.startsWith('renovate/')
  );
}

export function isRealRun(run: Run): boolean {
  if (run.id.startsWith('run_pr_')) return false;
  if (run.repo.startsWith('org/')) return false;
  return true;
}

export function tldrSummary(text: string | undefined, maxChars = 155): string {
  const clean = (text || '').replace(/\s+/g, ' ').trim();
  if (!clean) return '';
  if (clean.length <= maxChars) return clean;
  const firstSentence = clean.match(/^.{40,165}?[.!?](?:\s|$)/)?.[0]?.trim();
  if (firstSentence) return firstSentence;
  return `${clean.slice(0, maxChars - 1).trimEnd()}…`;
}

export function dedupeAutomationSessions(sessions: AutomationSession[]): AutomationSession[] {
  const seenAuditDay = new Set<string>();
  const out: AutomationSession[] = [];
  for (const s of sessions) {
    if (s.kind === 'pillar_audit') {
      const dayKey = `${s.repo_name}:${(s.updated_at || s.started_at || '').slice(0, 10)}`;
      if (seenAuditDay.has(dayKey)) continue;
      seenAuditDay.add(dayKey);
    }
    out.push(s);
  }
  return out;
}

export function scoreTextTone(score: number): string {
  if (score >= 80) return 'text-[#0e6b44]';
  if (score >= 60) return 'text-[#9a5504]';
  return 'text-[#b42318]';
}

export function scoreBarTone(score: number): string {
  if (score >= 80) return 'bg-[#0e6b44]';
  if (score >= 60) return 'bg-[#d97706]';
  return 'bg-[#d9481e]';
}

export function scoreBadgeTone(score: number): string {
  if (score >= 80) return 'bg-[#e7f4ee] text-[#0e6b44] border-[#b7e2cd]';
  if (score >= 60) return 'bg-[#fef4e5] text-[#9a5504] border-[#f4d7aa]';
  return 'bg-[#fdeceb] text-[#b42318] border-[#f6c5c2]';
}

export const PILLAR_LABELS: Record<string, string> = {
  performance: 'Performance',
  security_auth: 'Security & Auth',
  cost_billing: 'Cost & Billing',
  backlog_gap: 'Goal Gap',
};

export function shortTime(iso: string | undefined): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}
