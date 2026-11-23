export interface Cluster {
  name: string;
  environment: string;
  k8sVersion: string;
  nodes: number;
  gitRevision: string;
  status: 'healthy' | 'sleeping';
  overlayPath: string;
  connectCommand: string;
  connectPrereq: string;
}

export interface PortMapping {
  ip?: string;
  privatePort: number;
  publicPort?: number;
  type: string;
}

export interface WatchedContainer {
  id: string;
  name: string;
  image: string;
  tier: string;
  state: string;
  status: string;
  createdAt?: string;
  ports?: PortMapping[];
  labels?: Record<string, string>;
  logsCommand: string;
  inspectCommand?: string;
  statsCommand?: string;
}

export interface DockerWatchReport {
  daemonStatus: string;
  totalScanned?: number;
  containers: WatchedContainer[];
}

export interface PolicyFinding {
  id: string;
  ruleId: string;
  environment: string;
  resourceKind: string;
  resourceName: string;
  status: 'pass' | 'drift' | 'violation';
  missingKeys: string[];
  details?: Record<string, unknown>;
  source: string;
  observedAt: string;
}

export interface FleetSnapshot {
  id: string;
  clusterName: string;
  environment: string;
  desiredRevision: string;
  observedRevision: string;
  k8sVersion: string;
  alignmentState: 'aligned' | 'drifted' | 'sleeping' | 'degraded';
  summary?: Record<string, unknown>;
  recordedAt: string;
}

export interface AuditEntry {
  id: string;
  actorEmail: string;
  action: string;
  target: string;
  environment: string;
  metadata?: Record<string, unknown>;
  createdAt: string;
}

export interface ConfigItem {
  key: string;
  environment: string;
  value: string;
}

export interface SecretMeta {
  key: string;
  vaultPath: string;
  esoStatus: string;
}

export interface OverviewResponse {
  operator?: Operator;
  grafanaBaseUrl: string;
  summary: {
    clustersHealthy: string;
    gitopsStatus: string;
    activeAlerts: number;
    monthlySpendUsd: number;
  };
  clusters: Cluster[];
  configs: ConfigItem[];
  secrets: SecretMeta[];
  auditLogs?: AuditEntry[];
  dockerWatch?: DockerWatchReport;
  compliance?: {
    counts: { passing: number; drifted: number; violations: number };
    findings: PolicyFinding[];
  };
  fleetSnapshots?: FleetSnapshot[];
  /** Response fields that are placeholders, e.g. ["clusters", "summary.gitopsStatus"]. */
  sampleData?: string[];
}

export interface Operator {
  email: string;
  role: 'viewer' | 'operator' | 'admin';
  twoFaEnforced: boolean;
  hasTotp: boolean;
}

async function getJSON<T>(url: string): Promise<T | null> {
  const res = await fetch(url);
  if (res.status === 401) {
    window.location.href = '/login';
    return null;
  }
  if (!res.ok) throw new Error(`GET ${url} failed: HTTP ${res.status}`);
  return (await res.json()) as T;
}

/** The signed-in user (used by the page shell for the header). */
export function fetchMe(): Promise<Operator | null> {
  return getJSON<Operator>('/api/v1/me');
}

let overviewRequest: Promise<OverviewResponse | null> | null = null;

/**
 * Dashboard data. Cached per page load so the page script and the shell's
 * mobile dock share one request; pass refresh=true after a change.
 */
export function fetchOverview(refresh = false): Promise<OverviewResponse | null> {
  if (refresh || !overviewRequest) {
    overviewRequest = getJSON<OverviewResponse>('/api/v1/overview').then((data) => {
      if (data) markSampleData(data.sampleData ?? []);
      return data;
    });
  }
  return overviewRequest;
}

/**
 * Shows each <SampleBadge field="x"> whose field (or a sub-field like "x.y")
 * the server reports as placeholder data.
 */
function markSampleData(fields: string[]): void {
  document.querySelectorAll<HTMLElement>('[data-sample]').forEach((badge) => {
    const key = badge.dataset.sample ?? '';
    badge.hidden = !fields.some((f) => f === key || f.startsWith(`${key}.`));
  });
}

/** The environment chosen in the header filter ("all" or an environment name). */
export function getSelectedEnv(): string {
  return (document.getElementById('env-filter') as HTMLSelectElement | null)?.value ?? 'all';
}

/** True if item belongs to env; items tagged "all" match every env when includeAll is set. */
export function matchesEnv(item: { environment: string }, env: string, includeAll = false): boolean {
  return env === 'all' || item.environment === env || (includeAll && item.environment === 'all');
}

/**
 * Calls render when anything that affects how data is displayed changes: the
 * environment filter, or the local repo path / host OS used for VSCode links.
 */
export function onViewChange(render: () => void): void {
  document.getElementById('env-filter')?.addEventListener('change', render);
  window.addEventListener('kintsugi:repo-settings-changed', render);
}

export function formatPorts(ports?: PortMapping[]): string {
  if (!ports || ports.length === 0) return 'no exposed ports';
  return ports
    .map((p) =>
      p.publicPort
        ? `${p.ip ? `${p.ip}:` : ''}${p.publicPort}→${p.privatePort}/${p.type}`
        : `${p.privatePort}/${p.type}`
    )
    .join(', ');
}
