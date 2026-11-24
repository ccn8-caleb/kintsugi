// Block helpers for "Insert block" that don't need the vscode API (unit-tested).

export interface Param {
  type: 'string' | 'integer' | 'number' | 'boolean';
  title?: string;
  description?: string;
  default?: unknown;
  enum?: unknown[];
  pattern?: string;
}

export interface BlockDetail {
  id: string;
  slug: string;
  name: string;
  version: number;
  description: string;
  format: string;
  placement: { mode: string; path?: string; select?: Record<string, string>; strategy?: string };
  parametersSchema: { properties?: Record<string, Param>; required?: string[] };
}

/** Parameters in the order to ask: required first, then alphabetically. */
export function promptOrder(schema: BlockDetail['parametersSchema']): [string, Param][] {
  const required = new Set(schema.required ?? []);
  return Object.entries(schema.properties ?? {}).sort(
    ([a], [b]) => Number(required.has(b)) - Number(required.has(a)) || a.localeCompare(b),
  );
}

/**
 * Indents every line after the first by indent (the first line continues at
 * the cursor), and drops the trailing newline so the cursor's line ends cleanly.
 */
export function indentTo(text: string, indent: string): string {
  const lines = text.replace(/\n$/, '').split('\n');
  return lines.map((l, i) => (i === 0 || l === '' ? l : indent + l)).join('\n');
}

/** Where a block is normally placed, in words ("" for whole documents). */
export function placementHint(p: BlockDetail['placement']): string {
  const where = p.select && Object.keys(p.select).length ? ` of ${Object.entries(p.select).map(([k, v]) => `${k}=${v}`).join(', ')}` : '';
  switch (p.mode) {
    case 'merge':
      return p.path ? `under ${p.path}${where}` : `merged into each document${where}`;
    case 'into':
      return `inside matching blocks${p.path ? ` (${p.path})` : ''}`;
    case 'append':
      return 'at the top level of the file';
    default:
      return '';
  }
}
