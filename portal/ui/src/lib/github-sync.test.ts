import { describe, expect, it } from 'vitest';
import { intervalLabel, nearestStop, INTERVAL_STOPS, shortestSafeStop, sourceUse, type GitHubBudget } from './github-sync';

const budget = (over: Partial<GitHubBudget> = {}): GitHubBudget => ({
  source: 'public',
  repositories: 11,
  measured: 11,
  firstSyncsOnly: 0,
  countedPerSync: 40,
  worstPerSync: 150,
  rateLimit: 5000,
  rateLimitSeen: true,
  ...over,
});

describe('GitHub sync interval', () => {
  it('multiplies the per-sync cost by syncs an hour', () => {
    const u = sourceUse(budget(), 10, 200);
    expect(u.perHour).toBe(240);
    expect(u.worstPerHour).toBe(900);
    expect(u.usable).toBe(4800);
    expect(u.level).toBe('ok');
  });

  it('warns past half the usable limit and flags going over', () => {
    expect(sourceUse(budget({ countedPerSync: 50 }), 1, 200).level).toBe('warn'); // 3000 of 4800
    expect(sourceUse(budget({ countedPerSync: 90 }), 1, 200).level).toBe('over'); // 5400
    expect(sourceUse(budget({ countedPerSync: 90 }), 0, 200).perHour).toBe(0);
  });

  it('finds the shortest interval every source can afford', () => {
    expect(shortestSafeStop({ sources: [budget({ countedPerSync: 90 })], reserve: 200 })).toBe(2);
    expect(shortestSafeStop({ sources: [budget(), budget({ source: 'b', countedPerSync: 900 })], reserve: 200 })).toBe(15);
    expect(shortestSafeStop({ sources: [], reserve: 200 })).toBe(1);
    expect(shortestSafeStop({ sources: [budget({ countedPerSync: 1e6 })], reserve: 200 })).toBe(0);
  });

  it('orders the slider from most often to off, and snaps to the nearest stop', () => {
    expect(INTERVAL_STOPS[0]).toBe(1);
    expect(INTERVAL_STOPS.at(-1)).toBe(0);
    expect(INTERVAL_STOPS[nearestStop(10)]).toBe(10);
    expect(INTERVAL_STOPS[nearestStop(25)]).toBe(20);
    expect(INTERVAL_STOPS[nearestStop(5000)]).toBe(1440);
    expect(INTERVAL_STOPS[nearestStop(0)]).toBe(0);
    expect([0, 5, 60, 120, 1440].map(intervalLabel)).toEqual(['Off', 'Every 5 min', 'Every 1 hour', 'Every 2 hours', 'Once a day']);
  });
});
