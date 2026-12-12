import { describe, expect, it } from 'vitest';
import { byGroup, isDashboardView, needsAttention, summaryHtml, type SummaryCard } from './summary-cards';

const card = (id: string, over: Partial<SummaryCard> = {}): SummaryCard => ({ id, title: id, value: '1', detail: 'd', tone: 'ok', group: 'Host', ...over });

describe('summary cards', () => {
  const cards = [
    card('mem', { meter: { percent: 59 } }),
    card('disk', { tone: 'warn', meter: { percent: 84 } }),
    card('policy', { tone: 'fail', group: 'Policy' }),
    card('load'),
  ];

  it('lists what needs attention, the worst first', () => {
    expect(needsAttention(cards).map((c) => c.id)).toEqual(['policy', 'disk']);
  });

  it('groups in the order the user chose', () => {
    expect(byGroup([cards[2], ...cards.slice(0, 2)]).map(([g, l]) => [g, l.map((c) => c.id)])).toEqual([['Policy', ['policy']], ['Host', ['mem', 'disk']]]);
  });

  it('draws meters only in the views that have them, and keeps the order', () => {
    const quiet = summaryHtml(cards, 'quiet').value;
    const meters = summaryHtml(cards, 'meters').value;
    expect(quiet).not.toContain('stat-meter');
    expect(meters.match(/stat-meter/g)).toHaveLength(2);
    expect([...meters.matchAll(/data-card="(\w+)"/g)].map((m) => m[1])).toEqual(['mem', 'disk', 'policy', 'load']);
    expect(meters).toContain('width: 84.0%');
  });

  it('says in words what needs attention, not only in colour', () => {
    const out = summaryHtml(cards, 'quiet').value;
    expect(out).toContain('Act on this');
    expect(out).toContain('Check');
    expect(summaryHtml(cards, 'grouped').value).toContain('2 things need attention');
    expect(summaryHtml([cards[0]], 'grouped').value).toContain('Nothing needs attention');
  });

  it('draws a few items as segments and many as one split bar', () => {
    const few = summaryHtml([card('c', { meter: { percent: 71, count: 7, bad: 2 } })], 'meters').value;
    expect(few.match(/class="good"/g)).toHaveLength(5);
    expect(few.match(/class="bad"/g)).toHaveLength(2);
    const many = summaryHtml([card('c', { meter: { percent: 90, count: 200, bad: 20 } })], 'meters').value;
    expect(many.match(/<i /g)).toHaveLength(2);
    expect(many).toContain('width: 10.0%');
  });

  it('sets the name behind a value apart, in full in its title', () => {
    const c = card('cpu', { detail: '', subject: { label: 'Busiest', name: 'shop-api-1', value: '24%' } });
    for (const v of ['quiet', 'meters', 'grouped'] as const) {
      const out = summaryHtml([c], v).value;
      expect(out).toContain('<code title="shop-api-1">shop-api-1</code>');
      expect(out).not.toContain('stat-detail');
    }
  });

  it('escapes what the API sends', () => {
    const bad = card('x', { title: '<b>', detail: '<img>', tone: 'fail', subject: { label: '<b>', name: '"><img>', value: '<b>' } });
    for (const v of ['quiet', 'meters', 'grouped'] as const) expect(summaryHtml([bad], v).value).not.toMatch(/<b>|<img>/);
  });

  it('knows its views', () => {
    expect(isDashboardView('grouped')).toBe(true);
    expect(isDashboardView('classic')).toBe(false);
  });
});
