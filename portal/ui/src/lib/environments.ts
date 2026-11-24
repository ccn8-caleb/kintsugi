// Environments configured in Settings: the header filter's options and the
// names and colours shown wherever an environment slug appears.
import { html, type SafeHtml } from './html';

export interface Environment {
  slug: string;
  name: string;
  colour: string;
}

export interface EnvironmentSettings {
  environments: Environment[];
  /** Docker Compose project → environment slug. */
  composeProjects: Record<string, string>;
  /** Environment for watched containers with no label or mapping ("" = none). */
  hostDefault: string;
}

const SELECTED_KEY = 'kintsugi_env';

let request: Promise<EnvironmentSettings | null> | null = null;
let known: Environment[] = [];

/** Loads the environment settings once per page (refresh after saving them). */
export function fetchEnvironments(refresh = false): Promise<EnvironmentSettings | null> {
  if (refresh || !request) {
    request = fetch('/api/v1/environments')
      .then((res) => (res.ok ? (res.json() as Promise<EnvironmentSettings>) : null))
      .catch(() => null)
      .then((data) => {
        if (data) known = data.environments;
        return data;
      });
  }
  return request;
}

/** The environments loaded so far (empty until fetchEnvironments resolves). */
export const knownEnvironments = (): readonly Environment[] => known;

export function findEnvironment(slug: string): Environment | undefined {
  return known.find((e) => e.slug === slug);
}

/** Display name for a slug; unknown slugs (e.g. "all", or a removed one) show as-is. */
export function environmentName(slug: string): string {
  if (slug === 'all') return 'All environments';
  return findEnvironment(slug)?.name ?? slug;
}

/** Small coloured tag for an environment; empty for "" (unassigned). */
export function envTag(slug: string): SafeHtml {
  if (!slug) return html``;
  const env = findEnvironment(slug);
  // Colours are validated server-side as #rrggbb; html`` escapes them regardless.
  return html`<span class="env-tag" style="--env: ${env?.colour ?? 'var(--text-muted)'}">${env?.name ?? slug}</span>`;
}

export const savedEnvironment = (): string => localStorage.getItem(SELECTED_KEY) ?? 'all';
export const saveSelectedEnvironment = (slug: string): void => localStorage.setItem(SELECTED_KEY, slug);
