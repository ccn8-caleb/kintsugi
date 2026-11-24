// Compares generated files with what is already in the repository.
import type { GeneratedFile } from './portal';

export type ChangeStatus = 'new' | 'changed' | 'deleted' | 'unchanged';

export interface Change {
  path: string;
  status: ChangeStatus;
  content: string;
}

/**
 * Classifies each generated file: new (nothing at that path), changed (the
 * existing file differs), deleted (a file marked for removal that exists) or
 * unchanged (already as wanted, including a removal whose file is gone).
 * read returns a file's current text, or undefined if it doesn't exist.
 */
export async function classify(files: GeneratedFile[], read: (path: string) => Promise<string | undefined>): Promise<Change[]> {
  const out: Change[] = [];
  for (const f of files) {
    const current = await read(f.path);
    let status: ChangeStatus;
    if (f.delete) status = current === undefined ? 'unchanged' : 'deleted';
    else status = current === undefined ? 'new' : current === f.content ? 'unchanged' : 'changed';
    out.push({ path: f.path, status, content: f.content });
  }
  return out;
}

/** Splits a selection into what to write and what was skipped (for the report). */
export function summarize(changes: Change[], chosen: Set<string>): { written: string[]; skipped: string[] } {
  const written: string[] = [];
  const skipped: string[] = [];
  for (const c of changes) {
    (c.status !== 'unchanged' && chosen.has(c.path) ? written : skipped).push(c.path);
  }
  return { written, skipped };
}
