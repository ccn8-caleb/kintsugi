import { describe, expect, it } from 'vitest';
import type { Frame, TextFile } from './catalog';
import { defaultBinding, deleteBlock, depthOf, fits, formatOf, fromParts, inputsIn, isEdited, lineAbove, ownText, removeFrame, splitLines, tidy, toParts, withNewInputs } from './frames';

const frame = (slug: string, start: number, end: number, original = ''): Frame => ({ block: slug, slug, name: slug, version: 1, start, end, original });

// A comment, a Deployment with probes inside, and a Service.
const file = (): TextFile => ({
  path: 'app.yaml',
  format: 'k8s-yaml',
  text: '# ours\nkind: Deployment\nspec:\n  probe: 1\n  last: 2\n---\nkind: Service\n',
  frames: [frame('deployment', 1, 5, 'kind: Deployment\nspec:\n  last: 2'), frame('probes', 3, 4, '  probe: 1'), frame('service', 5, 7, '---\nkind: Service')],
});
const at = (f: Pick<TextFile, 'frames'>) => f.frames.map((x) => [x.slug, x.start, x.end]);

describe('frames', () => {
  it("compares a block's own text with what was added, without blocks inside it", () => {
    const f = file();
    expect(ownText(f.text, f.frames, 0)).toBe('kind: Deployment\nspec:\n  last: 2');
    expect(f.frames.map((_, i) => isEdited(f.text, f.frames, i))).toEqual([false, false, false]);
    const changed = f.text.replace('probe: 1', 'probe: 9');
    expect(f.frames.map((_, i) => isEdited(changed, f.frames, i))).toEqual([false, true, false]);
    expect(f.frames.map((_, i) => depthOf(f.frames, i))).toEqual([0, 1, 0]);
  });

  it('nests frames on the same lines in their order', () => {
    const frames = [frame('outer', 0, 2), frame('inner', 0, 2)];
    expect(frames.map((_, i) => depthOf(frames, i))).toEqual([0, 1]);
  });

  it('removes a frame and keeps the text', () => {
    const f = removeFrame(file(), 0);
    expect(f.text).toBe(file().text);
    expect(at(f)).toEqual([['probes', 3, 4], ['service', 5, 7]]);
  });

  it('deletes a block with what is inside it, and moves the rest up', () => {
    const f = deleteBlock(file(), 0);
    expect(f.text).toBe('# ours\n---\nkind: Service\n');
    expect(at(f)).toEqual([['service', 1, 3]]);
    const inner = deleteBlock(file(), 1);
    expect(at(inner)).toEqual([['deployment', 1, 4], ['service', 4, 6]]);
  });

  it('deleting all of a frame’s text by its inner block drops both', () => {
    const f = { ...file(), text: 'a\n', frames: [frame('outer', 0, 1), frame('inner', 0, 1)] };
    expect(deleteBlock(f, 1)).toMatchObject({ text: '', frames: [] });
  });

  it('makes room above a block, outside it', () => {
    const f = lineAbove(file(), 2);
    expect(splitLines(f.text)[5]).toBe('');
    expect(at(f)).toEqual([['deployment', 1, 5], ['probes', 3, 4], ['service', 6, 8]]);
    expect(at(lineAbove(file(), 1))).toEqual([['deployment', 1, 6], ['probes', 4, 5], ['service', 6, 8]]);
  });

  it('tidies what editing left', () => {
    expect(at({ frames: tidy([frame('b', 4, 8), frame('a', 2, 5), frame('gone', 3, 3), frame('long', 7, 99)], 9) })).toEqual([['a', 2, 5], ['b', 5, 8], ['long', 8, 9]]);
  });

  it('goes to parts and back', () => {
    const f = file();
    const parts = toParts(f);
    expect(parts).toHaveLength(3);
    expect(fromParts(parts)).toEqual({ text: f.text, frames: f.frames });
    const deployment = parts[1] as { parts: { text: string }[] };
    deployment.parts[0].text += '\n  more: 3';
    expect(at(fromParts(parts))).toEqual([['deployment', 1, 6], ['probes', 4, 5], ['service', 6, 8]]);
    expect(fromParts(toParts({ ...f, text: '', frames: [] }))).toEqual({ text: '', frames: [] });
  });
});

describe('adding a block', () => {
  const block = {
    parametersSchema: { properties: { name: { type: 'string' as const, pattern: '^a' }, team: { type: 'string' as const, title: 'Team' }, port: { type: 'integer' as const, default: 80 } }, required: ['name', 'team'] },
  };
  const schema = { properties: { app: { type: 'string' as const }, port: { type: 'integer' as const } }, required: ['app'] };

  it('starts with inputs of the same name', () => {
    expect(defaultBinding(block, schema)).toEqual({ name: '{{% .app %}}', port: '{{% .port %}}' });
    expect(defaultBinding(block, {})).toEqual({});
  });

  it('adds the inputs the settings ask for', () => {
    const r = withNewInputs(schema, block, { name: '{{% .app %}}', team: '{{% .team %}}', port: '{{% lower .other %}}0' });
    expect(r.added).toEqual(['team', 'other']);
    expect(r.schema.properties!.team).toEqual({ type: 'string', title: 'Team' });
    expect(r.schema.required).toEqual(['app', 'team', 'other']);
    expect(withNewInputs(schema, block, { name: 'fixed' }).schema).toBe(schema);
    expect(inputsIn('{{% .a %}}-{{% .b_2 %}} .c')).toEqual(['a', 'b_2']);
  });

  it('knows which files a block fits', () => {
    expect([fits('k8s-yaml', 'k8s-yaml'), fits('k8s-yaml', 'yaml'), fits('gha-yaml', 'k8s-yaml'), fits('hcl', 'yaml'), fits('k8s-yaml', 'hcl')]).toEqual([true, true, false, false, false]);
    expect(['a/main.tf', '.github/workflows/ci.yml', 'x.json', 'app.yaml'].map(formatOf)).toEqual(['hcl', 'gha-yaml', 'json', null]);
  });
});
