import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GeneratedFile } from '../portal';
import { classify, summarize } from '../review';

const file = (path: string, content: string): GeneratedFile => ({ path, content, format: 'yaml', sha256: '', size: 0 });

test('classify marks new, changed and unchanged files', async () => {
  const repo: Record<string, string> = { 'same.yaml': 'a: 1\n', 'edited.yaml': 'a: 1\n' };
  const changes = await classify(
    [file('new.yaml', 'a: 1\n'), file('same.yaml', 'a: 1\n'), file('edited.yaml', 'a: 2\n')],
    async (p) => repo[p],
  );
  assert.deepEqual(changes.map((c) => [c.path, c.status]), [
    ['new.yaml', 'new'],
    ['same.yaml', 'unchanged'],
    ['edited.yaml', 'changed'],
  ]);

  // Unchanged files are never "written", even if somehow selected.
  assert.deepEqual(summarize(changes, new Set(['new.yaml', 'same.yaml'])), {
    written: ['new.yaml'],
    skipped: ['same.yaml', 'edited.yaml'],
  });
});

test('classify: a file marked for deletion is deleted if present, unchanged if already gone', async () => {
  const files = [
    { path: '.kintsugi/policies/old.yaml', format: 'yaml', sha256: '', size: 0, content: '', delete: true },
    { path: '.kintsugi/policies/gone.yaml', format: 'yaml', sha256: '', size: 0, content: '', delete: true },
  ];
  const repo: Record<string, string> = { '.kintsugi/policies/old.yaml': 'id: old\n' };
  const changes = await classify(files, async (p) => repo[p]);
  assert.deepEqual(
    changes.map((c) => c.status),
    ['deleted', 'unchanged'],
  );
  assert.deepEqual(summarize(changes, new Set(['.kintsugi/policies/old.yaml'])), {
    written: ['.kintsugi/policies/old.yaml'],
    skipped: ['.kintsugi/policies/gone.yaml'],
  });
});
