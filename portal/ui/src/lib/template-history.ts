// Version history of a template: which versions to compare, and a template as
// text, so two versions can be shown as a diff. No DOM (unit-tested).
import type { Block, PreviewResult, Template } from './catalog';
import { paramsInOrder } from './schema';

export type Definition = Pick<Template, 'name' | 'description' | 'parametersSchema' | 'composition' | 'exampleValues'>;

/** Looks up a block version; undefined when it can't be read. */
export type BlockNames = (id: string) => Pick<Block, 'name' | 'version'> | undefined;

const indent = (text: string, by: string) =>
  text
    .replace(/\n$/, '')
    .split('\n')
    .map((l) => by + l)
    .join('\n');

/** The template as text: what it's called, what it asks for, and which blocks make up each file. */
export function describeTemplate(t: Definition, block: BlockNames): string {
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
    for (const inst of f.blocks) {
      const b = block(inst.block);
      out.push(`    - ${b ? `${b.name} v${b.version}` : `block ${inst.block}`}`);
      for (const [k, v] of Object.entries(inst.bind ?? {}).sort(([a], [b]) => a.localeCompare(b))) out.push(`        ${k} = ${v}`);
      const select = Object.entries(inst.select ?? {});
      if (select.length) out.push(`        only in: ${select.map(([k, v]) => `${k}=${v}`).join(', ')}`);
      if (inst.address) out.push(`        only at: ${inst.address}`);
      if (inst.override !== undefined) out.push('        own text:', indent(inst.override, '          '));
    }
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
