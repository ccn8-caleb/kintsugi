// Talks to the Kintsugi portal's generation endpoints. Free of the vscode API
// so it can be unit-tested with node:test.
import { createHash } from 'node:crypto';
import { checkRepoPath } from './paths';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const TOKEN = /^[0-9a-f]{48}$/;
const TIMEOUT_MS = 20_000;

export interface GeneratedFile {
  path: string;
  format: string;
  sha256: string;
  size: number;
  content: string;
  /** Remove this file instead of writing it (a retired policy rule). */
  delete?: boolean;
}

export interface Generation {
  id: string;
  /** template: rendered template files · policy: an approved Policy Studio change (portal ≥ phase 4). */
  kind?: 'template' | 'policy';
  /** Human-readable name, e.g. "Web service v3" or "Policy change: tf-required-tags". */
  title?: string;
  templateSlug: string;
  templateName: string;
  templateVersion: number;
  createdBy: string;
}

export interface FetchedGeneration {
  generation: Generation;
  files: GeneratedFile[];
}

/** An error to show the user as is. */
export class PortalError extends Error {}

export type FetchFn = typeof fetch;

/** Reads generation + token from vscode://concatn8.kintsugi-bridge/apply?generation=…&token=… */
export function parseApplyQuery(query: string): { generation: string; token: string } {
  const params = new URLSearchParams(query);
  const generation = params.get('generation') ?? '';
  const token = params.get('token') ?? '';
  if (!UUID.test(generation) || !TOKEN.test(token)) {
    throw new PortalError('This Kintsugi link is malformed. Use "Open in VSCode" in the portal again.');
  }
  return { generation, token };
}

/**
 * Validates the kintsugi.portalUrl setting. The portal address always comes
 * from this setting, never from a link, so a web page can't point the
 * extension at another server.
 */
export function portalBaseUrl(raw: string): URL {
  let url: URL;
  try {
    url = new URL(raw.trim());
  } catch {
    throw new PortalError(`The kintsugi.portalUrl setting "${raw}" is not a valid URL.`);
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new PortalError('kintsugi.portalUrl must start with http:// or https://.');
  }
  if (url.username || url.password || url.search || url.hash) {
    throw new PortalError('kintsugi.portalUrl must be a plain address (no credentials, query or #fragment).');
  }
  if (!url.pathname.endsWith('/')) url.pathname += '/';
  return url;
}

function endpoint(base: URL, id: string, action: 'files' | 'applied'): URL {
  return new URL(`api/v1/generations/${encodeURIComponent(id)}/${action}`, base);
}

async function call(fetchFn: FetchFn, url: URL, init: RequestInit): Promise<unknown> {
  let res: Response;
  try {
    // redirect: 'error' keeps the token from being sent anywhere else.
    res = await fetchFn(url, { ...init, redirect: 'error', signal: AbortSignal.timeout(TIMEOUT_MS) });
  } catch (err) {
    throw new PortalError(`Can't reach the Kintsugi portal at ${url.origin} (${(err as Error).message}). Check the kintsugi.portalUrl setting.`);
  }
  const text = await res.text();
  let body: unknown;
  try {
    body = text ? JSON.parse(text) : undefined;
  } catch {
    body = undefined;
  }
  if (!res.ok) {
    const message = (body as { error?: unknown } | undefined)?.error;
    throw new PortalError(typeof message === 'string' ? `Kintsugi portal: ${message}` : `Kintsugi portal answered ${res.status} ${res.statusText}.`);
  }
  return body;
}

function sha256(text: string): string {
  return createHash('sha256').update(text, 'utf8').digest('hex');
}

/** Fetches a generation's files with its one-time token and checks them. */
export async function fetchGeneration(base: URL, id: string, token: string, fetchFn: FetchFn = fetch): Promise<FetchedGeneration> {
  const body = (await call(fetchFn, endpoint(base, id, 'files'), {
    headers: { Authorization: `Bearer ${token}`, Accept: 'application/json' },
  })) as Partial<FetchedGeneration> | undefined;

  const generation = body?.generation;
  if (!generation || generation.id !== id || !Array.isArray(body?.files)) {
    throw new PortalError('The Kintsugi portal sent an unexpected response.');
  }
  const seen = new Set<string>();
  for (const f of body.files) {
    if (typeof f?.path !== 'string' || typeof f.content !== 'string') {
      throw new PortalError('The Kintsugi portal sent a malformed file entry.');
    }
    const problem = checkRepoPath(f.path);
    if (problem) throw new PortalError(`Refusing a generated file whose path ${problem}.`);
    if (seen.has(f.path)) throw new PortalError(`The generated files list "${f.path}" twice.`);
    seen.add(f.path);
    if (sha256(f.content) !== f.sha256 || Buffer.byteLength(f.content, 'utf8') !== f.size) {
      throw new PortalError(`"${f.path}" doesn't match its checksum; it may have been altered in transit.`);
    }
  }
  return { generation, files: body.files };
}

/** Tells the portal which files were written and which were skipped. */
export async function reportApplied(
  base: URL,
  id: string,
  token: string,
  written: string[],
  skipped: string[],
  fetchFn: FetchFn = fetch,
): Promise<void> {
  await call(fetchFn, endpoint(base, id, 'applied'), {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ written, skipped }),
  });
}

/** What to call a generation in messages. */
export function generationLabel(g: Generation): string {
  return g.title || `${g.templateName} v${g.templateVersion}`;
}
