import { describe, expect, it } from 'vitest';
import { describeTemplate, joinFiles, previousVersion, type Definition } from './template-history';

const blocks: Record<string, { name: string; version: number }> = { d: { name: 'Deployment', version: 2 } };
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
        blocks: [
          { block: 'd', bind: { replicas: '{{% .replicas %}}', name: '{{% .app %}}' }, select: { name: 'web' } },
          { block: 'gone', override: 'a: 1\nb: 2\n' },
        ],
      },
    ],
  },
  exampleValues: { app: 'demo' },
};

describe('describeTemplate', () => {
  it('lists inputs, files, blocks and their settings', () => {
    expect(describeTemplate(template, (id) => blocks[id])).toBe(`name: Web service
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
    - Deployment v2
        name = {{% .app %}}
        replicas = {{% .replicas %}}
        only in: name=web
    - block gone
        own text:
          a: 1
          b: 2
`);
  });

  it('reads the same whatever order settings were typed in', () => {
    const other = structuredClone(template);
    other.composition.files[0].blocks[0].bind = { name: '{{% .app %}}', replicas: '{{% .replicas %}}' };
    expect(describeTemplate(other, (id) => blocks[id])).toBe(describeTemplate(template, (id) => blocks[id]));
  });

  it('says so when there is nothing yet', () => {
    const text = describeTemplate({ name: 'New', description: 'x', parametersSchema: {}, composition: { files: [] }, exampleValues: {} }, () => undefined);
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
