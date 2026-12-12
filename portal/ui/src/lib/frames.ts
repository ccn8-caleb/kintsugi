// A template file is text, and a frame marks the lines a block added: it stays,
// whatever is typed in it, until someone removes it. Pure functions on both
// (unit-tested); lib/frame-editor.ts draws them. Mirrors internal/templates/text.go.
import type { Block, Format, Frame, Schema, TextFile } from './catalog';

/** The lines of text, without an empty one for a final newline. */
export function splitLines(text: string): string[] {
  const t = text.endsWith('\n') ? text.slice(0, -1) : text;
  return t === '' ? [] : t.split('\n');
}

const join = (lines: string[]) => (lines.length ? `${lines.join('\n')}\n` : '');

/** Outer frames first, then in file order. */
const inOrder = (a: Frame, b: Frame) => a.start - b.start || b.end - a.end;

const inside = (inner: Frame, outer: Frame) => inner !== outer && inner.start >= outer.start && inner.end <= outer.end;

/** How many frames are around frames[i]. Two frames on the same lines: the earlier one is outside. */
export function depthOf(frames: Frame[], i: number): number {
  const f = frames[i];
  return frames.filter((o, j) => inside(f, o) && (o.start !== f.start || o.end !== f.end || j < i)).length;
}

/** The frame's text without what other blocks added inside it. */
export function ownText(text: string, frames: Frame[], i: number): string {
  const f = frames[i];
  const inner = frames.filter((o, j) => inside(o, f) && (o.start !== f.start || o.end !== f.end || j > i));
  return splitLines(text)
    .slice(f.start, f.end)
    .filter((_, n) => !inner.some((o) => f.start + n >= o.start && f.start + n < o.end))
    .join('\n');
}

export const isEdited = (text: string, frames: Frame[], i: number): boolean => ownText(text, frames, i) !== frames[i].original;

/**
 * Frames as editing left them: in order, within the text, none without lines,
 * and none overlapping only partly (joining two lines can do that: the first
 * frame keeps the line).
 */
export function tidy(frames: Frame[], lineCount: number): Frame[] {
  const out: Frame[] = [];
  for (const frame of [...frames].sort(inOrder)) {
    const f = { ...frame, start: Math.max(0, frame.start), end: Math.min(frame.end, lineCount) };
    for (const o of out) if (f.start > o.start && f.start < o.end && f.end > o.end) f.start = o.end;
    if (f.end > f.start) out.push(f);
  }
  return out.sort(inOrder);
}

/** Removes the frame and keeps its text. */
export function removeFrame(file: TextFile, i: number): TextFile {
  return { ...file, frames: file.frames.filter((_, j) => j !== i) };
}

/** Deletes the block: its text, and everything inside it. */
export function deleteBlock(file: TextFile, i: number): TextFile {
  const { start, end } = file.frames[i];
  const lines = splitLines(file.text);
  lines.splice(start, end - start);
  const move = (line: number) => (line <= start ? line : line >= end ? line - (end - start) : start);
  const frames = file.frames.filter((f, j) => j !== i && !inside(f, file.frames[i])).map((f) => ({ ...f, start: move(f.start), end: move(f.end) }));
  return { ...file, text: join(lines), frames: tidy(frames, lines.length) };
}

/** Adds an empty line above the block, outside its frame: the only way there when it's first, or follows another. */
export function lineAbove(file: TextFile, i: number): TextFile {
  const at = file.frames[i].start;
  const lines = splitLines(file.text);
  lines.splice(at, 0, '');
  const frames = file.frames.map((f, j) => {
    const around = inside(file.frames[i], f) && f.start < at;
    if (around) return { ...f, end: f.end + 1 };
    // Frames starting on the same line and around this one: the line goes above them too.
    return f.start >= at || j === i ? { ...f, start: f.start + 1, end: f.end + 1 } : f;
  });
  return { ...file, text: join(lines), frames };
}

// ---- As fields, for touch screens -------------------------------------------------------

/** A file as nested parts: stretches of text, and framed blocks holding more of both. */
export type Part = { text: string } | { frame: Frame; parts: Part[] };

export function toParts(file: TextFile): Part[] {
  const lines = splitLines(file.text);
  const build = (from: number, to: number, frames: Frame[]): Part[] => {
    const parts: Part[] = [];
    let at = from;
    let rest = frames;
    while (rest.length) {
      const [f, ...others] = rest;
      if (f.start > at) parts.push({ text: lines.slice(at, f.start).join('\n') });
      const children = others.filter((o) => o.end <= f.end);
      parts.push({ frame: f, parts: build(f.start, f.end, children) });
      at = f.end;
      rest = others.filter((o) => o.start >= f.end);
    }
    if (to > at) parts.push({ text: lines.slice(at, to).join('\n') });
    return parts;
  };
  return build(0, lines.length, tidy(file.frames, lines.length));
}

export function fromParts(parts: Part[]): Pick<TextFile, 'text' | 'frames'> {
  const lines: string[] = [];
  const frames: Frame[] = [];
  const walk = (list: Part[]) => {
    for (const p of list) {
      if ('text' in p) {
        lines.push(...p.text.split('\n'));
        continue;
      }
      const f = { ...p.frame, start: lines.length };
      frames.push(f);
      walk(p.parts);
      f.end = lines.length;
    }
  };
  walk(parts);
  return { text: join(lines), frames: tidy(frames, lines.length) };
}

// ---- Adding a block ------------------------------------------------------------------------

/** Whether a block can go into a file of this format (formatsCompatible on the server). */
export function fits(file: Format, block: Format): boolean {
  return file === block || (file !== 'hcl' && (block === 'yaml' || block === 'json'));
}

/** What a block's settings start as: the template's input of the same name, or its app name. The demo records these (internal/demo/record.go). */
export function defaultBinding(block: Pick<Block, 'parametersSchema'>, schema: Schema): Record<string, string> {
  const inputs = schema.properties ?? {};
  const bind: Record<string, string> = {};
  for (const name of Object.keys(block.parametersSchema.properties ?? {})) {
    if (name in inputs) bind[name] = placeholder(name);
    else if (name === 'name' && 'app' in inputs) bind[name] = placeholder('app');
  }
  return bind;
}

export const placeholder = (name: string) => `{{% .${name} %}}`;

/** Names of the inputs a setting uses. */
export const inputsIn = (value: string): string[] => [...value.matchAll(/\{\{%[^%]*?\.([A-Za-z_]\w*)/g)].map((m) => m[1]);

/**
 * The template's inputs with the ones the settings refer to and it lacks. One
 * named after the block's own setting is copied from it, with its checks.
 */
export function withNewInputs(schema: Schema, block: Pick<Block, 'parametersSchema'>, bind: Record<string, string>): { schema: Schema; added: string[] } {
  const properties = { ...schema.properties };
  const required = [...(schema.required ?? [])];
  const added: string[] = [];
  const own = block.parametersSchema;
  for (const name of Object.values(bind).flatMap(inputsIn)) {
    if (name in properties) continue;
    const from = own.properties?.[name];
    properties[name] = from ? structuredClone(from) : { type: 'string' };
    if (!from || (own.required?.includes(name) && from.default === undefined)) required.push(name);
    added.push(name);
  }
  return { schema: added.length ? { ...schema, properties, required } : schema, added };
}

/** The format a path says it is, if any. */
export function formatOf(path: string): Format | null {
  if (/\.(tf|tfvars|hcl)$/.test(path)) return 'hcl';
  if (path.endsWith('.json')) return 'json';
  if (/(^|\/)\.github\/workflows\/[^/]+\.ya?ml$/.test(path)) return 'gha-yaml';
  return null;
}
