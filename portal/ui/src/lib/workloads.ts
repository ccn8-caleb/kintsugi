// Workloads: the source-neutral model behind the Platform Containers views
// (portal/internal/workload). Docker today; Kubernetes later, same shape.

export type ContainerView = 'list' | 'tile' | 'network';

export interface WorkloadPort {
  hostIp?: string;
  hostPort?: number;
  port: number;
  protocol: string;
  localOnly?: boolean;
}

export interface Entrypoint {
  kind: 'port' | 'route';
  label: string;
  via?: string;
  network?: string;
  localOnly?: boolean;
}

export interface Privilege {
  kind: 'docker-socket' | 'socket-proxy' | 'host-network';
  detail: string;
}

export interface ResourcePoint {
  at: string;
  cpuPercent: number;
  memoryBytes: number;
}

export interface Resources {
  cpuPercent: number;
  memoryBytes: number;
  memoryLimitBytes: number;
  netRxPerSec: number;
  netTxPerSec: number;
  diskReadPerSec: number;
  diskWritePerSec: number;
  pids: number;
  sampledAt: string;
  partial: boolean;
  history: ResourcePoint[];
}

export interface Workload {
  id: string;
  source: 'docker' | 'kubernetes';
  name: string;
  /** Compose project (Docker) or namespace (Kubernetes); "" if none. */
  group: string;
  tier: string;
  environment: string;
  image: string;
  state: string;
  status: string;
  health?: 'healthy' | 'unhealthy' | 'starting';
  exitCode?: number;
  createdAt: string;
  watched: boolean;
  networks: string[];
  ports: WorkloadPort[];
  entrypoints: Entrypoint[];
  privileges: Privilege[];
  labels: Record<string, string>;
  resources?: Resources;
  commands: Record<'logs' | 'inspect' | 'stats', string>;
}

export interface WorkloadSource {
  kind: string;
  name: string;
  state: string;
  message: string;
  totalScanned: number;
}

export interface WorkloadNetwork {
  name: string;
  source: string;
  watched: number;
  peers: number;
}

export interface WorkloadsReport {
  sources: WorkloadSource[];
  workloads: Workload[];
  peers: Workload[];
  networks: WorkloadNetwork[];
  view: ContainerView;
  grafanaDashboardUrl: string;
  historyIntervalSeconds: number;
}

export async function fetchWorkloads(): Promise<WorkloadsReport | null> {
  const res = await fetch('/api/v1/workloads');
  if (res.status === 401) {
    window.location.href = '/login';
    return null;
  }
  if (!res.ok) throw new Error(`GET /api/v1/workloads failed: HTTP ${res.status}`);
  return (await res.json()) as WorkloadsReport;
}

export function saveContainerView(view: ContainerView): Promise<Response> {
  return fetch('/api/v1/me/container-view', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ view }),
  });
}

export function formatWorkloadPorts(ports: WorkloadPort[]): string {
  if (ports.length === 0) return 'no exposed ports';
  return ports
    .map((p) => (p.hostPort ? `${p.hostIp ? `${p.hostIp}:` : ''}${p.hostPort}→${p.port}/${p.protocol}` : `${p.port}/${p.protocol}`))
    .join(', ');
}

/** Short badge text for a privilege. */
export const PRIVILEGE_LABEL: Record<Privilege['kind'], string> = {
  'docker-socket': 'Docker socket',
  'socket-proxy': 'Socket proxy',
  'host-network': 'Host network',
};
