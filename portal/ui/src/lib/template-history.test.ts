import { describe, expect, it } from 'vitest';
import { describeTemplate, joinFiles, previousVersion, type Definition } from './template-history';

const frame = (slug: string, start: number, end: number) => ({ block: slug, slug, name: slug, version: 2, start, end, original: '' });
const template: Definition = {
  name: 'Web service',
  description: '',
  parametersSchema: {
    properties: {
      replicas: { type: 'integer', default: 2, minimum: 1, maximum: 10 },
      env: { type: 'string', enum: ['staging', 'production'] },
      app: { type: 'string', title: 'App name', pattern: '^[a-z]+$' },
    },
    required: ['app'],
  },
  composition: {
    files: [
      {
        path: 'apps/{{% .app %}}.yaml',
        format: 'k8s-yaml',
        text: '# ours\nkind: Deployment\nspec:\n\n  probe: 1\n',
        frames: [frame('deployment', 1, 5), frame('probes', 4, 5)],
      },
    ],
  },
  exampleValues: { app: 'demo' },
};

describe('describeTemplate', () => {
  it('lists inputs and files, and where blocks start and end', () => {
    expect(describeTemplate(template)).toBe(`name: Web service
description: —

inputs:
  app:
    type: string, required
    label: App name
    pattern: ^[a-z]+$
    example: demo
  env:
    type: string
    options: staging, production
  replicas:
    type: integer
    default: 2
    range: 1..10

files:
  apps/{{% .app %}}.yaml (k8s-yaml):
    # ours
    # kintsugi:block deployment v2
    kind: Deployment
    spec:

    # kintsugi:block probes v2
      probe: 1
    # kintsugi:end probes
    # kintsugi:end deployment
`);
  });

  it('says so when there is nothing yet', () => {
    const text = describeTemplate({ name: 'New', description: 'x', parametersSchema: {}, composition: { files: [] }, exampleValues: {} });
    expect(text).toContain('inputs:\n  none');
    expect(text).toContain('files:\n  none');
  });
});

it('joins generated files by path, and keeps problems', () => {
  expect(
    joinFiles({
      files: [
        { path: 'b.yaml', format: 'yaml', content: 'b: 1' },
        { path: 'a.yaml', format: 'yaml', content: 'a: 1\n\n' },
      ],
      problems: [{ instance: 0, block: 'Deployment', message: 'name is required' }],
    })
  ).toBe('# ──── a.yaml\na: 1\n\n# ──── b.yaml\nb: 1\n\n# problem: Deployment: name is required\n');
});

describe('previousVersion', () => {
  const v = (version: number, status: 'draft' | 'in_review' | 'published' | 'deprecated') => ({ id: String(version), version, status });
  it('prefers the newest released version before this one', () => {
    expect(previousVersion([v(4, 'draft'), v(3, 'published'), v(2, 'deprecated'), v(1, 'published')], { version: 4 })?.version).toBe(3);
    expect(previousVersion([v(3, 'published'), v(2, 'deprecated')], { version: 3 })?.version).toBe(2);
  });
  it('has none for a first version', () => {
    expect(previousVersion([v(1, 'draft')], { version: 1 })).toBeUndefined();
  });
});
