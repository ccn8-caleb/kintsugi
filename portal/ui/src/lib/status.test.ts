import { describe, expect, it } from 'vitest';
import type { FleetSnapshot } from './api';
import { alignmentTone, auditActionTone, clusterTone, containerTone, findingTone, pill } from './status';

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

  it('maps cluster and container states', () => {
    expect([clusterTone('healthy'), clusterTone('sleeping')]).toEqual(['ok', 'warn']);
    expect([containerTone('running'), containerTone('exited')]).toEqual(['ok', 'warn']);
  });
});

describe('pill', () => {
  it('renders an escaped label with the tone class', () => {
    expect(pill('<b>', 'fail').value).toBe('<span class="pill pill-fail">&lt;b&gt;</span>');
  });
});
