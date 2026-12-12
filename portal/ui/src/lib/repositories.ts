// Formatting and ordering for the Repositories page (GitHub sync, decision 006).
// Everything from GitHub (titles, branch and workflow names, authors) is
// untrusted: it goes through html`` as text, and links only when http(s).
import type { GitHubBranch, GitHubCIState, GitHubPullRequest, GitHubRepository, GitHubRun } from './api';
import type { SafeHtml } from './html';
import { pill, type Tone } from './status';

/** A link GitHub gave, or '' unless it's an absolute http(s) URL. */
export function safeHref(url: string | null | undefined): string {
  return url && /^https?:\/\/[^/]/i.test(url) ? url : '';
}

const CI: Record<GitHubCIState, [string, Tone]> = {
  success: ['passing', 'ok'],
  failure: ['failing', 'fail'],
  pending: ['running', 'warn'],
  '': ['no CI', 'neutral'],
};

export function ciPill(state: GitHubCIState): SafeHtml {
  const [label, tone] = CI[state] ?? CI[''];
  return pill(label, tone);
}

export function reviewPill(pr: Pick<GitHubPullRequest, 'draft' | 'reviewState'>): SafeHtml {
  if (pr.draft) return pill('draft', 'neutral');
  switch (pr.reviewState) {
    case 'approved':
      return pill('approved', 'ok');
    case 'changes_requested':
      return pill('changes requested', 'fail');
    case 'commented':
      return pill('commented', 'neutral');
    default:
      return pill('no review', 'neutral');
  }
}

/** A run's or job's state: running until completed, then its conclusion. */
export function runTone(r: Pick<GitHubRun, 'status' | 'conclusion'>): [string, Tone] {
  if (r.status !== 'completed') return [r.status.replace(/_/g, ' ') || 'queued', 'warn'];
  switch (r.conclusion) {
    case 'success':
      return ['success', 'ok'];
    case 'neutral':
    case 'skipped':
      return [r.conclusion, 'neutral'];
    default:
      return [r.conclusion.replace(/_/g, ' ') || 'unknown', 'fail'];
  }
}

export function runPill(r: Pick<GitHubRun, 'status' | 'conclusion'>): SafeHtml {
  const [label, tone] = runTone(r);
  return pill(label, tone);
}

/** "3 ahead · 12 behind", "merged" when it has nothing the default branch lacks, "not compared yet". */
export function branchNote(b: Pick<GitHubBranch, 'ahead' | 'behind'>): string {
  if (b.ahead === null || b.behind === null) return 'not compared yet';
  if (b.ahead === 0) return b.behind === 0 ? 'same as default' : `merged · ${b.behind} behind`;
  return `${b.ahead} ahead · ${b.behind} behind`;
}

/**
 * How much a repository needs attention, lowest first: failing checks or a
 * failed sync, then pull requests to review or merge, then work waiting to
 * be released, then the rest.
 */
export function attention(r: GitHubRepository): number {
  if (r.failingPullRequests > 0 || r.defaultBranchCi === 'failure' || r.syncError) return 0;
  if (r.openPullRequests > 0) return 1;
  if ((r.unreleasedCommits ?? 0) > 0) return 2;
  return 3;
}

export function sortRepositories(repos: GitHubRepository[]): GitHubRepository[] {
  return [...repos].sort((a, b) => attention(a) - attention(b) || a.fullName.toLowerCase().localeCompare(b.fullName.toLowerCase()));
}

/** Open pull requests by repository, failing first, then most recently updated. */
export function pullsByRepository(pulls: GitHubPullRequest[]): Map<string, GitHubPullRequest[]> {
  const out = new Map<string, GitHubPullRequest[]>();
  for (const p of pulls) {
    const key = p.repository.toLowerCase();
    out.set(key, [...(out.get(key) ?? []), p]);
  }
  for (const list of out.values()) {
    list.sort((a, b) => Number(b.ciState === 'failure') - Number(a.ciState === 'failure') || b.updatedAt.localeCompare(a.updatedAt));
  }
  return out;
}

/** The runs for one commit, newest first. */
export function runsFor(runs: GitHubRun[], sha: string): GitHubRun[] {
  return runs.filter((r) => r.headSha === sha).sort((a, b) => (b.startedAt ?? b.updatedAt).localeCompare(a.startedAt ?? a.updatedAt));
}

/** "just now", "5 min ago", "3 h ago", "2 days ago". */
export function ago(iso: string | null, now = Date.now()): string {
  if (!iso) return 'never';
  const s = Math.max(0, (now - new Date(iso).getTime()) / 1000);
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  const d = Math.floor(s / 86400);
  return d === 1 ? '1 day ago' : `${d} days ago`;
}
