// Undo and redo for a page whose whole content fits in one string (the template
// builder, as JSON). Every edit keeps the content after it. No DOM (unit-tested).

export interface Step<Selected> {
  content: string;
  /** What was selected with this content on screen. */
  selected: Selected;
  /** The tab the undone or redone edit was made on, to show what changed. */
  tab: string;
}

export interface Undo<Selected> {
  /** Starts over from content, with nothing to undo. */
  reset(content: string, selected: Selected): void;
  /**
   * Keeps an edit. Edits from the same source (a field being typed in) without a
   * pause between them are one step; null never joins another.
   */
  record(step: Step<Selected>, source: unknown, now?: number): void;
  /** Selecting isn't an edit, but undoing the next one comes back to it. */
  select(selected: Selected): void;
  /** Ends the current step: undo can come back to exactly this (after a save). */
  seal(): void;
  undo(): Step<Selected> | null;
  redo(): Step<Selected> | null;
  canUndo(): boolean;
  canRedo(): boolean;
}

export function createUndo<Selected>(limit = 200, pauseMs = 1000): Undo<Selected> {
  let steps: Step<Selected>[] = [];
  let at = -1;
  let source: unknown = null;
  let last = 0;

  return {
    reset(content, selected) {
      steps = [{ content, selected, tab: '' }];
      at = 0;
      source = null;
    },
    record(step, from, now = Date.now()) {
      if (step.content === steps[at].content) return;
      steps.length = at + 1; // a new edit drops what was undone
      const joins = at > 0 && from !== null && from === source && now - last < pauseMs;
      if (joins) steps[at] = step;
      else at = steps.push(step) - 1;
      source = from;
      last = now;
      // Typed and deleted again in one go: nothing to undo.
      if (joins && steps[at - 1].content === step.content) {
        steps.pop();
        at--;
        source = null;
      }
      if (steps.length > limit + 1) {
        steps.shift();
        at--;
      }
    },
    select(selected) {
      steps[at] = { ...steps[at], selected };
    },
    seal() {
      source = null;
    },
    undo() {
      if (at <= 0) return null;
      source = null;
      const { tab } = steps[at--];
      return { ...steps[at], tab };
    },
    redo() {
      if (at >= steps.length - 1) return null;
      source = null;
      return steps[++at];
    },
    canUndo: () => at > 0,
    canRedo: () => at < steps.length - 1,
  };
}
