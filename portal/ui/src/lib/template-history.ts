// Version history of a template: which versions to compare, and a template as
// text, so two versions can be shown as a diff. No DOM (unit-tested).
import type { FileSpec, PreviewResult, Template } from './catalog';
import { splitLines } from './frames';
import { paramsInOrder } from './schema';

export type Definition = Pick<Template, 'name' | 'description' | 'parametersSchema' | 'composition' | 'exampleValues'>;

/** A file's text, with a comment line where each block starts and ends. */
function describeFile(f: FileSpec): string[] {
  const lines = splitLines(f.text ?? '');
  const frames = f.frames ?? [];
  const out: string[] = [];
  for (let n = 0; n <= lines.length; n++) {
    out.push(...frames.filter((b) => b.end === n).reverse().map((b) => `# kintsugi:end ${b.slug}`));
    out.push(...frames.filter((b) => b.start === n).map((b) => `# kintsugi:block ${b.slug} v${b.version}`));
    if (n < lines.length) out.push(lines[n]);
  }
  return out;
}

/** The template as text: what it's called, what it asks for, and its files. */
export function describeTemplate(t: Definition): string {
  const out = [`name: ${t.name}`, `description: ${t.description || '—'}`, '', 'inputs:'];
  const required = new Set(t.parametersSchema.required ?? []);
  const params = paramsInOrder(t.parametersSchema);
  if (params.length === 0) out.push('  none');
  for (const [name, p] of params) {
    out.push(`  ${name}:`, `    type: ${p.type}${required.has(name) ? ', required' : ''}`);
    if (p.title) out.push(`    label: ${p.title}`);
    if (p.description) out.push(`    description: ${p.description}`);
    if (p.default !== undefined) out.push(`    default: ${p.default}`);
    if (p.enum?.length) out.push(`    options: ${p.enum.join(', ')}`);
    if (p.pattern) out.push(`    pattern: ${p.pattern}`);
    if (p.minLength !== undefined || p.maxLength !== undefined) out.push(`    length: ${p.minLength ?? ''}..${p.maxLength ?? ''}`);
    if (p.minimum !== undefined || p.maximum !== undefined) out.push(`    range: ${p.minimum ?? ''}..${p.maximum ?? ''}`);
    const example = t.exampleValues[name];
    if (example !== undefined) out.push(`    example: ${example}`);
  }
  out.push('', 'files:');
  if (t.composition.files.length === 0) out.push('  none');
  for (const f of t.composition.files) {
    out.push(`  ${f.path} (${f.format}):`);
    out.push(...describeFile(f).map((l) => (l ? `    ${l}` : '')));
  }
  return `${out.join('\n')}\n`;
}

/** Generated files as one text, by path, with the problems that kept any from being generated. */
export function joinFiles(r: Pick<PreviewResult, 'files' | 'problems'>): string {
  const files = [...r.files].sort((a, b) => a.path.localeCompare(b.path)).map((f) => `# ──── ${f.path}\n${f.content.replace(/\n*$/, '\n')}`);
  const problems = r.problems.map((p) => `# problem: ${[p.file, p.block, p.message].filter(Boolean).join(': ')}\n`);
  return [...files, ...problems].join('\n');
}

/** The version to compare `current` with at first: the newest one released before it, else the newest before it. */
export function previousVersion<T extends Pick<Template, 'id' | 'version' | 'status'>>(versions: T[], current: Pick<Template, 'version'>): T | undefined {
  const older = versions.filter((v) => v.version < current.version).sort((a, b) => b.version - a.version);
  return older.find((v) => v.status === 'published' || v.status === 'deprecated') ?? older[0];
}
