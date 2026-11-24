// Repository path checks for generated files. checkRepoPath mirrors the
// portal's templates.CheckPath (portal/internal/templates/engine.go); both
// sides check, so a bug or a tampered response on one side isn't enough.
import * as fs from 'node:fs/promises';
import * as path from 'node:path';

export const MAX_PATH_LENGTH = 300;

/** Returns why p is not a safe repository-relative file path, or undefined if it is. */
export function checkRepoPath(p: string): string | undefined {
  if (p === '') return 'is empty';
  if (p.length > MAX_PATH_LENGTH) return `is longer than ${MAX_PATH_LENGTH} characters`;
  if (p.startsWith('/') || p.includes('\\') || p.includes(':')) return `"${p}" must be a relative path with forward slashes`;
  if (/[\x00\n\r]/.test(p)) return 'contains control characters';
  if (p.endsWith('/')) return `"${p}" names a directory, not a file`;
  for (const seg of p.split('/')) {
    if (seg === '' || seg === '.' || seg === '..') return `"${p}" must not contain empty, . or .. segments`;
    if (seg === '.git') return `"${p}" must not write inside .git`;
  }
  return undefined;
}

function isInside(root: string, target: string): boolean {
  const rel = path.relative(root, target);
  return rel === '' || (!rel.startsWith('..') && !path.isAbsolute(rel));
}

/**
 * Resolves a repository-relative path to an absolute path inside root, or
 * throws. Symlinks are resolved: a link inside the repository that points
 * elsewhere can't be used to write outside it.
 */
export async function resolveInRepo(root: string, rel: string): Promise<string> {
  const problem = checkRepoPath(rel);
  if (problem) throw new Error(`Refusing path ${problem}`);
  const realRoot = await fs.realpath(root);
  const target = path.resolve(realRoot, ...rel.split('/'));
  if (!isInside(realRoot, target)) throw new Error(`Refusing "${rel}": outside the repository`);

  // The nearest part of the path that already exists must resolve inside the repository.
  let existing = target;
  for (;;) {
    try {
      const real = await fs.realpath(existing);
      if (!isInside(realRoot, real)) throw new Error(`Refusing "${rel}": it leads outside the repository through a symbolic link`);
      if (existing === target && (await fs.stat(real)).isDirectory()) throw new Error(`Refusing "${rel}": a directory exists at that path`);
      break;
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code !== 'ENOENT') throw err;
      const parent = path.dirname(existing);
      if (parent === existing) break;
      existing = parent;
    }
  }
  return target;
}
