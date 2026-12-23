// Helpers for native Orca ADE (`orca://`) deep links in the Option A Hybrid workflow:
// darkfactory = autonomous control plane, risk gate, objectives & SRE Hub;
// Orca = interactive desktop IDE, Monaco diff editor & native iOS/Android terminal companion.

export function buildOrcaWorktreeURL(repoPathOrName: string, branch: string, worktreeName?: string): string {
  const params = new URLSearchParams();
  params.set('repo', repoPathOrName);
  params.set('name', worktreeName || branch.replace(/[^a-zA-Z0-9_-]+/g, '-').slice(0, 48));
  if (branch) {
    params.set('branch', branch);
  }
  return `orca://worktree/create?${params.toString()}`;
}

export function buildOrcaOrchestrationURL(opts: {
  title: string;
  repoPathOrName: string;
  prompt?: string;
  objective?: string;
}): string {
  const params = new URLSearchParams();
  params.set('title', opts.title);
  params.set('repo', opts.repoPathOrName);
  if (opts.prompt) params.set('prompt', opts.prompt.slice(0, 1200));
  if (opts.objective) params.set('objective', opts.objective.slice(0, 600));
  return `orca://orchestration/new?${params.toString()}`;
}
