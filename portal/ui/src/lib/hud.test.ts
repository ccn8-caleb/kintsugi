import { describe, expect, it } from 'vitest';
import { alertsHtml, diffCards, hudLayout, MAX_SHOWN, type Change } from './hud';
import type { SummaryCard } from './summary-cards';

const card = (id: string, value: string, tone: SummaryCard['tone'] = 'ok', detail = ''): SummaryCard => ({ id, title: id, value, detail, tone, group: 'G' });
const at = new Date('2026-12-12T10:00:00Z');
const diff = (a: SummaryCard, b: SummaryCard) => diffCards([a], [b], at).map((c) => c.kind);

describe('HUD changes', () => {
  it('reports counts that change, but measurements only when they cross a threshold', () => {
    expect(diff(card('containers', '7 / 7'), card('containers', '6 / 7', 'warn'))).toEqual(['warn']);
    expect(diff(card('templates', '1', 'neutral'), card('templates', '2', 'neutral'))).toEqual(['neutral']);
    expect(diff(card('container_cpu', '41%'), card('container_cpu', '55%'))).toEqual([]);
    expect(diff(card('host_storage', '89%', 'warn'), card('host_storage', '90%', 'fail'))).toEqual(['fail']);
    expect(diff(card('uptime', '1h 2m'), card('uptime', '1h 3m'))).toEqual([]);
  });

  it('says when a card recovers, and ignores ok against neutral', () => {
    expect(diff(card('containers', '6 / 7', 'warn'), card('containers', '7 / 7'))).toEqual(['ok']);
    expect(diff(card('host_load', '1', 'ok'), card('host_load', '1', 'neutral'))).toEqual([]);
  });

  it('ignores a moving window letting go of old items', () => {
    expect(diff(card('pipelines', '18'), card('pipelines', '17'))).toEqual([]);
    expect(diff(card('pipelines', '9'), card('pipelines', '10'))).toEqual(['neutral']);
  });

  it('reports a new scan, not the old one ageing', () => {
    expect(diff(card('last_scan', '40m ago'), card('last_scan', '41m ago'))).toEqual([]);
    expect(diff(card('last_scan', '41m ago'), card('last_scan', 'just now'))).toEqual(['neutral']);
  });

  it('puts the worst first, and ignores added or removed cards', () => {
    const before = [card('users', '1'), card('containers', '2 / 2'), card('gone', '1')];
    const after = [card('users', '2'), card('containers', '1 / 2', 'fail'), card('templates', '1')];
    expect(diffCards(before, after, at).map((c) => c.id)).toEqual(['containers', 'users']);
  });
});

describe('HUD layout', () => {
  it('fills the screen with the largest tiles that fit', () => {
    expect(hudLayout(4, 1900, 950, 16)).toMatchObject({ cols: 2, rows: 2 });
    expect(hudLayout(12, 1900, 950, 16)).toMatchObject({ cols: 4, rows: 3 });
    expect(hudLayout(3, 1000, 1800, 16)).toMatchObject({ cols: 1, rows: 3 });
    expect(hudLayout(1, 3800, 2000, 16).scale).toBe(3);
  });

  it('scrolls rather than shrink below readable', () => {
    expect(hudLayout(12, 360, 600, 11)).toEqual({ cols: 2, rows: 0, scale: 1 });
    expect(hudLayout(0, 1000, 800, 16).cols).toBe(1);
  });
});

describe('HUD alert bar', () => {
  const change = (over: Partial<Change> = {}): Change => ({ id: 'containers', title: 'Containers', from: '7 / 7', to: '6 / 7', detail: 'd', kind: 'warn', at, ...over });

  it('shows the newest changes and counts the rest', () => {
    expect(alertsHtml([], at).value).toContain('No changes since');
    const out = alertsHtml(Array.from({ length: MAX_SHOWN + 2 }, () => change()), at).value;
    expect(out.match(/<li/g)).toHaveLength(MAX_SHOWN);
    expect(out).toContain('+2 earlier');
    expect(out).toContain('7 / 7 → 6 / 7');
    expect(alertsHtml([change({ kind: 'ok', from: '84%', to: '84%' })], at).value).toMatch(/84% · d · recovered/);
  });

  it('escapes what the API sends', () => {
    expect(alertsHtml([change({ title: '<b>', from: '<b>', to: '<b>x', detail: '<img>' })], at).value).not.toMatch(/<b>|<img>/);
  });
});
