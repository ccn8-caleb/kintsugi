import { describe, expect, it } from 'vitest';
import type { GitHubPullRequest, GitHubRepository, GitHubRun } from './api';
import { ago, attention, branchNote, ciPill, pullsByRepository, reviewPill, runTone, runsFor, safeHref, sortRepositories } from './repositories';

const repo = (over: Partial<GitHubRepository>): GitHubRepository => ({
  fullName: 'o/r',
  htmlUrl: 'https://github.com/o/r',
  defaultBranch: 'development',
  private: false,
  archived: false,
  latestRelease: '',
  latestTag: '',
  unreleasedCommits: 0,
  syncedAt: null,
  syncError: '',
  source: 'public',
  openPullRequests: 0,
  failingPullRequests: 0,
  branches: 2,
  branchesWithoutPullRequest: [],
  defaultBranchCi: 'success',
  ...over,
});

const pull = (over: Partial<GitHubPullRequest>): GitHubPullRequest => ({
  repository: 'o/r',
  number: 1,
  title: 't',
  author: 'a',
  headRef: 'feat/x',
  headSha: 's1',
  headRepository: 'o/r',
  baseRef: 'development',
  draft: false,
  state: 'open',
  htmlUrl: 'https://github.com/o/r/pull/1',
  createdAt: '2026-12-01T00:00:00Z',
  updatedAt: '2026-12-01T00:00:00Z',
  closedAt: null,
  mergedAt: null,
  reviewState: '',
  ciState: 'success',
  ...over,
});

describe('safeHref', () => {
  it('keeps http(s) links only', () => {
    expect(safeHref('https://github.com/o/r')).toBe('https://github.com/o/r');
    expect(safeHref('HTTP://host/x')).toBe('HTTP://host/x');
    expect(safeHref('javascript:alert(1)')).toBe('');
    expect(safeHref('//evil.example/x')).toBe('');
    expect(safeHref('https:///x')).toBe('');
    expect(safeHref(null)).toBe('');
  });
});

describe('pills', () => {
  it('names CI and review states', () => {
    expect(ciPill('failure').value).toContain('failing');
    expect(ciPill('pending').value).toContain('running');
    expect(ciPill('').value).toContain('no CI');
    expect(reviewPill({ draft: true, reviewState: 'approved' }).value).toContain('draft');
    expect(reviewPill({ draft: false, reviewState: 'changes_requested' }).value).toContain('changes requested');
  });
  it('reads run states', () => {
    expect(runTone({ status: 'in_progress', conclusion: '' })).toEqual(['in progress', 'warn']);
    expect(runTone({ status: 'completed', conclusion: 'success' })).toEqual(['success', 'ok']);
    expect(runTone({ status: 'completed', conclusion: 'skipped' })).toEqual(['skipped', 'neutral']);
    expect(runTone({ status: 'completed', conclusion: 'timed_out' })).toEqual(['timed out', 'fail']);
  });
});

describe('branchNote', () => {
  it('describes a branch against the default', () => {
    expect(branchNote({ ahead: 3, behind: 12 })).toBe('3 ahead · 12 behind');
    expect(branchNote({ ahead: 0, behind: 4 })).toBe('merged · 4 behind');
    expect(branchNote({ ahead: 0, behind: 0 })).toBe('same as default');
    expect(branchNote({ ahead: null, behind: null })).toBe('not compared yet');
  });
});

describe('ordering', () => {
  it('puts repositories needing attention first', () => {
    const quiet = repo({ fullName: 'o/a' });
    const release = repo({ fullName: 'o/b', unreleasedCommits: 3 });
    const review = repo({ fullName: 'o/c', openPullRequests: 1 });
    const failing = repo({ fullName: 'o/d', openPullRequests: 1, failingPullRequests: 1 });
    const broken = repo({ fullName: 'o/e', syncError: 'GitHub said no' });
    expect(attention(broken)).toBe(0);
    expect(sortRepositories([quiet, release, review, failing, broken]).map((r) => r.fullName)).toEqual(['o/d', 'o/e', 'o/c', 'o/b', 'o/a']);
  });
  it('groups pull requests by repository, failing first', () => {
    const m = pullsByRepository([
      pull({ number: 1, updatedAt: '2026-12-03T00:00:00Z' }),
      pull({ number: 2, ciState: 'failure', updatedAt: '2026-12-01T00:00:00Z' }),
      pull({ repository: 'O/S', number: 3 }),
    ]);
    expect(m.get('o/r')?.map((p) => p.number)).toEqual([2, 1]);
    expect(m.get('o/s')?.map((p) => p.number)).toEqual([3]);
  });
  it('finds one commit’s runs, newest first', () => {
    const run = (id: number, sha: string, startedAt: string): GitHubRun => ({
      id,
      workflow: 'CI',
      event: 'push',
      headSha: sha,
      headBranch: 'b',
      fromFork: false,
      status: 'completed',
      conclusion: 'success',
      htmlUrl: '',
      startedAt,
      updatedAt: startedAt,
      jobs: [],
      runNumber: id,
      pipelineRunKey: '',
    });
    const runs = [run(1, 'a', '2026-12-01T00:00:00Z'), run(2, 'b', '2026-12-02T00:00:00Z'), run(3, 'a', '2026-12-03T00:00:00Z')];
    expect(runsFor(runs, 'a').map((r) => r.id)).toEqual([3, 1]);
  });
});

describe('ago', () => {
  const now = Date.parse('2026-12-12T12:00:00Z');
  it('says how long ago', () => {
    expect(ago(null, now)).toBe('never');
    expect(ago('2026-12-12T11:59:30Z', now)).toBe('just now');
    expect(ago('2026-12-12T11:55:00Z', now)).toBe('5 min ago');
    expect(ago('2026-12-12T09:00:00Z', now)).toBe('3 h ago');
    expect(ago('2026-12-11T12:00:00Z', now)).toBe('1 day ago');
  });
});
