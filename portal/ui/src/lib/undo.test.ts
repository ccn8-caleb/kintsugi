import { describe, expect, it } from 'vitest';
import { createUndo } from './undo';

const step = (content: string, selected = 0, tab = 'template') => ({ content, selected, tab });

function start(limit?: number) {
  const u = createUndo<number>(limit, 1000);
  u.reset('a', 0);
  return u;
}

describe('undo', () => {
  it('goes back and forward, and stops at both ends', () => {
    const u = start();
    expect(u.canUndo()).toBe(false);
    expect(u.undo()).toBeNull();
    u.record(step('b'), null);
    u.record(step('c'), null);
    expect(u.undo()?.content).toBe('b');
    expect(u.undo()?.content).toBe('a');
    expect(u.canUndo()).toBe(false);
    expect(u.redo()?.content).toBe('b');
    expect(u.redo()?.content).toBe('c');
    expect(u.redo()).toBeNull();
  });

  it('a new edit drops what was undone', () => {
    const u = start();
    u.record(step('b'), null);
    u.undo();
    u.record(step('c'), null);
    expect(u.canRedo()).toBe(false);
    expect(u.undo()?.content).toBe('a');
  });

  it('typing in one field is one step, until a pause, another field or a save', () => {
    const u = start();
    u.record(step('b'), 'name', 0);
    u.record(step('bb'), 'name', 500);
    u.record(step('bbb'), 'name', 1400);
    u.record(step('paused'), 'name', 3000);
    u.record(step('other'), 'slug', 3100);
    u.seal();
    u.record(step('after save'), 'slug', 3200);
    expect(['other', 'paused', 'bbb', 'a'].map(() => u.undo()?.content)).toEqual(['other', 'paused', 'bbb', 'a']);
  });

  it('typing after an undo is a new step', () => {
    const u = start();
    u.record(step('b'), 'name', 0);
    u.record(step('c'), 'other', 10);
    u.undo();
    u.record(step('d'), 'name', 20);
    expect(u.undo()?.content).toBe('b');
  });

  it('ignores an edit that changes nothing, or is typed and deleted in one go', () => {
    const u = start();
    u.record(step('a'), 'name', 0);
    expect(u.canUndo()).toBe(false);
    u.record(step('ab'), 'name', 10);
    u.record(step('a'), 'name', 20);
    expect(u.canUndo()).toBe(false);
  });

  it("comes back to what was selected before the edit, on the edit's tab", () => {
    const u = start();
    u.record(step('b', 1, 'template'), null);
    u.select(7);
    u.record(step('c', 2, 'inputs'), null);
    expect(u.undo()).toEqual({ content: 'b', selected: 7, tab: 'inputs' });
    expect(u.redo()).toEqual({ content: 'c', selected: 2, tab: 'inputs' });
  });

  it('keeps a limited number of steps', () => {
    const u = start(2);
    for (const c of ['b', 'c', 'd']) u.record(step(c), null);
    expect(u.undo()?.content).toBe('c');
    expect(u.undo()?.content).toBe('b');
    expect(u.undo()).toBeNull();
  });
});
