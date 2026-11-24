// Authenticated calls to the Kintsugi portal API with a personal access token
// (Settings → Access tokens). Free of the vscode API so it can be unit-tested.
import { PortalError, type FetchFn } from './portal';

export const TOKEN_PATTERN = /^kpat_[0-9a-f]{48}$/;
const TIMEOUT_MS = 20_000;

export interface Me {
  email: string;
  role: 'viewer' | 'operator' | 'admin';
}

export class PortalClient {
  constructor(
    private readonly base: URL,
    private readonly token: string,
    private readonly fetchFn: FetchFn = fetch,
  ) {
    if (!TOKEN_PATTERN.test(token)) throw new PortalError('That is not a Kintsugi access token (they start with kpat_). Create one in the portal under Settings → Access tokens.');
  }

  get origin(): string {
    return this.base.origin;
  }

  /** A portal page (not API) URL, e.g. for "Open in portal". */
  page(path: string): string {
    return new URL(path.replace(/^\//, ''), this.base).toString();
  }

  get<T>(path: string): Promise<T> {
    return this.call<T>('GET', path);
  }

  post<T>(path: string, body?: unknown): Promise<T> {
    return this.call<T>('POST', path, body);
  }

  request<T>(method: 'GET' | 'POST' | 'PUT' | 'DELETE', path: string, body?: unknown): Promise<T> {
    return this.call<T>(method, path, body);
  }

  private async call<T>(method: string, path: string, body?: unknown): Promise<T> {
    const url = new URL(path.replace(/^\//, ''), this.base);
    let res: Response;
    try {
      res = await this.fetchFn(url, {
        method,
        // redirect: 'error' keeps the token from being sent anywhere else.
        redirect: 'error',
        signal: AbortSignal.timeout(TIMEOUT_MS),
        headers: {
          Authorization: `Bearer ${this.token}`,
          Accept: 'application/json',
          ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch (err) {
      throw new PortalError(`Can't reach the Kintsugi portal at ${url.origin} (${(err as Error).message}). Check the kintsugi.portalUrl setting.`);
    }
    const text = await res.text();
    let data: unknown;
    try {
      data = text ? JSON.parse(text) : undefined;
    } catch {
      data = undefined;
    }
    if (res.status === 401) {
      throw new PortalError('Kintsugi: your access token is invalid, expired or revoked. Run "Kintsugi: Sign in" with a new one.');
    }
    if (!res.ok) {
      const d = data as { error?: unknown; problems?: unknown; parameters?: unknown } | undefined;
      const list = Array.isArray(d?.problems)
        ? (d!.problems as unknown[]).map(String)
        : d?.parameters && typeof d.parameters === 'object'
          ? Object.entries(d.parameters as Record<string, unknown>).map(([k, v]) => `${k} ${String(v)}`)
          : [];
      const problems = list.length ? ` (${list.join('; ')})` : '';
      throw new PortalError(typeof d?.error === 'string' ? `Kintsugi portal: ${d.error}${problems}` : `Kintsugi portal answered ${res.status} ${res.statusText}.`);
    }
    return data as T;
  }
}
