import assert from 'node:assert/strict';
import * as fs from 'node:fs/promises';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { checkRepoPath, resolveInRepo } from '../paths';

test('checkRepoPath mirrors the portal rules', () => {
  for (const ok of ['gitops/apps/shop/deployment.yaml', '.github/workflows/ci.yml', 'main.tf', 'a'.repeat(300)]) {
    assert.equal(checkRepoPath(ok), undefined, ok);
  }
  const bad = ['', '/etc/passwd', '../x', 'a/../b', './a', 'a//b', 'a/', 'C:/x', 'a\\b', '.git/config',
    'x/.git/hooks/pre-commit', 'a\nb', 'a\x00b', 'a'.repeat(301)];
  for (const p of bad) assert.notEqual(checkRepoPath(p), undefined, JSON.stringify(p));
});

test('resolveInRepo keeps writes inside the repository', async () => {
  const tmp = await fs.realpath(await fs.mkdtemp(path.join(os.tmpdir(), 'kintsugi-paths-')));
  try {
    const root = path.join(tmp, 'repo');
    const outside = path.join(tmp, 'outside');
    await fs.mkdir(root);
    await fs.mkdir(outside);
    await fs.writeFile(path.join(outside, 'secret.txt'), 'x');

    assert.equal(await resolveInRepo(root, 'gitops/apps/x.yaml'), path.join(root, 'gitops', 'apps', 'x.yaml'));
    await assert.rejects(resolveInRepo(root, '../outside/secret.txt'), /Refusing/);

    // A symlinked folder or file inside the repo can't redirect the write elsewhere.
    await fs.symlink(outside, path.join(root, 'link'));
    await assert.rejects(resolveInRepo(root, 'link/new.yaml'), /symbolic link/);
    await fs.symlink(path.join(outside, 'secret.txt'), path.join(root, 'file-link'));
    await assert.rejects(resolveInRepo(root, 'file-link'), /symbolic link/);

    await fs.mkdir(path.join(root, 'dir'));
    await assert.rejects(resolveInRepo(root, 'dir'), /directory/);

    // Opening the repo through a symlink is fine: paths resolve to the real folder.
    await fs.symlink(root, path.join(tmp, 'repo-alias'));
    assert.equal(await resolveInRepo(path.join(tmp, 'repo-alias'), 'a.yaml'), path.join(root, 'a.yaml'));
  } finally {
    await fs.rm(tmp, { recursive: true, force: true });
  }
});
