import { describe, expect, it } from 'vitest';
import { sparklinePoints } from './sparkline';

describe('sparklinePoints', () => {
  it('needs two samples', () => {
    expect(sparklinePoints([], { minTop: 5 })).toBe('');
    expect(sparklinePoints([3], { minTop: 5 })).toBe('');
  });
  it('minTop: zero-based, with minTop as the floor of the scale', () => {
    expect(sparklinePoints([0, 5], { minTop: 5 })).toBe('0.0,23.0 100.0,1.0');
    // top = max(5, 2): small values sit low instead of filling the box
    expect(sparklinePoints([1, 2], { minTop: 5 })).toBe('0.0,18.6 100.0,14.2');
    expect(sparklinePoints([0, 50, 100], { minTop: 5 })).toBe('0.0,23.0 50.0,12.0 100.0,1.0');
  });
  it('minSpan: scaled from the series minimum, at least minSpan tall', () => {
    expect(sparklinePoints([200, 212], { minSpan: 10 })).toBe('0.0,23.0 100.0,1.0');
    // a 1-unit wobble on a 10-unit span stays small
    expect(sparklinePoints([200, 201], { minSpan: 10 })).toBe('0.0,23.0 100.0,20.8');
  });
});
