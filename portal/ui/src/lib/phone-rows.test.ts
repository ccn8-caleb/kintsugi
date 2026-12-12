import { describe, expect, it } from 'vitest';
import { FIRST, moreRows, STEP } from './phone-rows';

describe('rows on phones', () => {
  it('hides nothing when the rows fit', () => {
    expect(moreRows(0, FIRST)).toBeNull();
    expect(moreRows(FIRST, FIRST)).toBeNull();
    expect(moreRows(80, Infinity)).toBeNull();
  });

  it('opens a step at a time', () => {
    expect(moreRows(84, 5)).toEqual({ next: 5 + STEP, label: 'Show 10 more (5 of 84 shown)' });
  });

  it('opens the last few together', () => {
    expect(moreRows(17, 5)).toEqual({ next: 17, label: 'Show 12 more (5 of 17 shown)' });
    expect(moreRows(6, 5)?.next).toBe(6);
  });
});
