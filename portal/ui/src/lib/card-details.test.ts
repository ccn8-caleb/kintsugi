import { describe, expect, it } from 'vitest';
import type { AuditEntry, AuditFindingsResponse, GitHubPullRequest, PipelineRun, PolicyFinding } from './api';
import { auditLogBody, cardBody, containersBody, findingsBody, MAX_ITEMS, orderContainers, pipelineRunsBody, pullRequestsBody } from './card-details';
import type { SummaryCard } from './summary-cards';
import type { Workload } from './workloads';

const card = (over: Partial<SummaryCard> = {}): SummaryCard => ({ id: 'uptime', title: 'T', value: '1', detail: 'd', tone: 'ok', group: 'G', ...over });
const workload = (name: string, state: string, cpu: number, mem: number) =>
  ({ id: `docker:${name}`, name, state, status: state, resources: { cpuPercent: cpu, memoryBytes: mem, partial: false } }) as unknown as Workload;
const finding = (resourceName: string, status: PolicyFinding['status'], over: Partial<PolicyFinding> = {}) =>
  ({ resourceName, status, ruleId: 'r', environment: 'development', missingKeys: [], ...over }) as PolicyFinding;
const findings = (list: PolicyFinding[]) => ({ findings: list }) as AuditFindingsResponse;
const run = (runKey: string, outcome: PipelineRun['outcome']) =>
  ({ repository: 'o/r', runKey, outcome, started: '2026-12-01T00:00:00Z', steps: 1, failed: 0, wallMs: 0, slowest: 's', slowestMs: 0, ref: '' }) as unknown as PipelineRun;
const entry = (actorEmail: string, action: string) => ({ actorEmail, action, target: 't', environment: 'all', createdAt: '2026-12-01T00:00:00Z' }) as AuditEntry;

describe('card details', () => {
  it('links to the page behind a card, and to Users only for admins', () => {
    expect(cardBody(card({ id: 'pipelines' }), 'viewer').value).toContain('href="/pipelines"');
    expect(cardBody(card({ id: 'users' }), 'operator').value).not.toContain('href=');
    expect(cardBody(card({ id: 'users' }), 'admin').value).toContain('href="/settings#users"');
    expect(cardBody(card(), 'admin').value).not.toContain('href=');
  });

  it('orders containers by trouble or by use', () => {
    const all = [workload('a', 'running', 1, 30), workload('b', 'running', 9, 10), workload('c', 'exited', 0, 0)];
    const names = (by: 'state' | 'cpu' | 'memory') => orderContainers(all, by).map((w) => w.name);
    expect(names('cpu')).toEqual(['b', 'a', 'c']);
    expect(names('memory')).toEqual(['a', 'b', 'c']);
    expect(names('state').slice(-2)).toEqual(['a', 'b']);
    expect(containersBody(all, 'cpu').value).toContain('data-open-container="docker:b"');
  });

  it('lists what fails policy, violations first, with the reason', () => {
    const out = findingsBody(findings([finding('drifting', 'drift', { details: { reason: 'old' } }), finding('fine', 'pass'), finding('bad', 'violation', { missingKeys: ['owner'] })])).value;
    expect(out.indexOf('bad')).toBeLessThan(out.indexOf('drifting'));
    expect(out).toContain('missing <code>owner</code>');
    expect(out).toContain('old');
    expect(out).not.toContain('fine');
    expect(findingsBody(findings([finding('fine', 'pass')])).value).toContain('Every checked resource passes');
  });

  it('says how many a long list leaves out', () => {
    const many = Array.from({ length: MAX_ITEMS + 3 }, (_, i) => finding(`x${i}`, 'drift'));
    expect(findingsBody(findings(many)).value).toContain('And 3 more.');
  });

  it("shows only the card's runs, failed first", () => {
    const out = pipelineRunsBody([run('ci:github:3', 'ok'), run('ci:github:2', 'failed'), run('ci:github:1', 'ok')], 2).value;
    expect(out.indexOf('github #2')).toBeLessThan(out.indexOf('github #3'));
    expect(out).not.toContain('github #1');
    expect(out).toContain('run=ci%3Agithub%3A3');
  });

  it('filters sign-ins, and says when the page of entries ran out', () => {
    const log = [entry('a@example.com', 'auth.login'), entry('b@example.com', 'audit.run')];
    const out = auditLogBody(log, 5, true, true).value;
    expect(out).toContain('a@example.com');
    expect(out).not.toContain('b@example.com');
    expect(out).toContain('From the latest 2');
    expect(auditLogBody(log, 2, false, true).value).not.toContain('From the latest');
  });

  it('escapes what the API sends, and links only to http(s)', () => {
    const pr = { number: 1, title: '<img>', htmlUrl: 'javascript:alert(1)', repository: '<b>', author: '<b>', headRef: '<b>', baseRef: 'm', updatedAt: '', ciState: '', reviewState: '', draft: false } as unknown as GitHubPullRequest;
    const bad = finding('<img>', 'violation', { missingKeys: ['<b>'], details: { reason: '<b>' } });
    const out = pullRequestsBody([pr]).value + findingsBody(findings([bad])).value + cardBody(card({ value: '<b>', subject: { label: '<b>', name: '<img>', value: '<b>' } }), 'admin').value;
    expect(out).not.toMatch(/<b>|<img>|javascript:/);
  });
});
