import { describe, expect, it } from 'vitest';
import type { FleetSnapshot } from './api';
import { alignmentTone, auditActionTone, clusterTone, containerLabel, byContainerUrgency, containerShortLabel, containerSummary, containerTone, findingTone, pill } from './status';

const snapshot = (over: Partial<FleetSnapshot>): FleetSnapshot => ({
  id: '1',
  clusterName: 'c',
  environment: 'development',
  desiredRevision: 'main@abc',
  observedRevision: 'main@abc',
  k8sVersion: '1.31',
  alignmentState: 'aligned',
  recordedAt: '2026-01-01T00:00:00Z',
  ...over,
});

describe('status tones', () => {
  it('maps finding statuses', () => {
    expect([findingTone('pass'), findingTone('drift'), findingTone('violation')]).toEqual(['ok', 'warn', 'fail']);
  });

  it('treats an "aligned" snapshot with differing revisions as failing', () => {
    expect(alignmentTone(snapshot({}))).toBe('ok');
    expect(alignmentTone(snapshot({ observedRevision: 'main@def' }))).toBe('fail');
    expect(alignmentTone(snapshot({ alignmentState: 'sleeping' }))).toBe('warn');
    expect(alignmentTone(snapshot({ alignmentState: 'drifted' }))).toBe('fail');
  });

  it('colours audit actions by outcome suffix', () => {
    expect(auditActionTone('cli.run.failed')).toBe('fail');
    expect(auditActionTone('cli.run.passed')).toBe('ok');
    expect(auditActionTone('auth.login')).toBe('neutral');
  });

  it('maps cluster states', () => {
    expect([clusterTone('healthy'), clusterTone('sleeping')]).toEqual(['ok', 'warn']);
  });

  it('accounts for container health and exit codes', () => {
    expect(containerTone({ state: 'running' })).toBe('ok');
    expect(containerTone({ state: 'running', health: 'healthy' })).toBe('ok');
    expect(containerTone({ state: 'running', health: 'unhealthy' })).toBe('fail');
    expect(containerTone({ state: 'running', health: 'starting' })).toBe('warn');
    expect(containerTone({ state: 'exited', exitCode: 0 })).toBe('neutral');
    expect(containerTone({ state: 'exited', exitCode: 137 })).toBe('fail');
    expect(containerTone({ state: 'restarting' })).toBe('warn');
    expect(containerLabel({ state: 'exited', exitCode: 137 })).toBe('exited (137)');
    expect(containerLabel({ state: 'running', health: 'unhealthy' })).toBe('running · unhealthy');
  });
});

describe('pill', () => {
  it('renders an escaped label with the tone class', () => {
    expect(pill('<b>', 'fail').value).toBe('<span class="pill pill-fail">&lt;b&gt;</span>');
  });
});

describe('containerShortLabel', () => {
  it('prefers the health result, then the state', () => {
    expect(containerShortLabel({ state: 'running', health: 'healthy' })).toBe('healthy');
    expect(containerShortLabel({ state: 'running', health: 'unhealthy' })).toBe('unhealthy');
    expect(containerShortLabel({ state: 'running' })).toBe('running');
    expect(containerShortLabel({ state: 'exited', exitCode: 0 })).toBe('exited (0)');
    expect(containerShortLabel({ state: 'paused', health: 'healthy' })).toBe('paused');
  });
});

describe('containerSummary', () => {
  it('counts running, unhealthy (also running), stopped and other, skipping zeros', () => {
    expect(
      containerSummary([
        { state: 'running', health: 'healthy' },
        { state: 'running', health: 'unhealthy' },
        { state: 'running' },
        { state: 'exited' },
        { state: 'dead' },
        { state: 'paused' },
      ])
    ).toBe('3 running · 1 unhealthy · 2 stopped · 1 other');
    expect(containerSummary([{ state: 'running' }])).toBe('1 running');
    expect(containerSummary([])).toBe('none');
  });
});

describe('byContainerUrgency', () => {
  it('puts failing, then warning, then stopped before healthy, keeping order within a group', () => {
    const list = [
      { name: 'a', state: 'running', health: 'healthy' as const },
      { name: 'b', state: 'exited', exitCode: 0 },
      { name: 'c', state: 'running', health: 'starting' as const },
      { name: 'd', state: 'running' },
      { name: 'e', state: 'exited', exitCode: 137 },
      { name: 'f', state: 'running', health: 'unhealthy' as const },
    ];
    expect(byContainerUrgency(list).map((c) => c.name)).toEqual(['e', 'f', 'c', 'b', 'a', 'd']);
    expect(list[0].name).toBe('a'); // input untouched
  });
});
