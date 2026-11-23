import { buildVscodeTerminalUri } from './vscode';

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
  operator?: { email: string; role: string; twoFaEnforced?: boolean; hasTotp?: boolean };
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
}

let activeCommand = '';

export async function fetchOverview(): Promise<OverviewResponse | null> {
  const res = await fetch('/api/v1/overview');
  if (res.status === 401) {
    window.location.href = '/login';
    return null;
  }
  const data = (await res.json()) as OverviewResponse;
  syncHeaderBadges(data);
  return data;
}

export function syncHeaderBadges(data: OverviewResponse): void {
  const opBadge = document.getElementById('operator-badge');
  if (opBadge && data.operator) {
    opBadge.textContent = `${data.operator.email} (${data.operator.role})`;
  }
  const adminNav = document.getElementById('nav-admin');
  if (adminNav) adminNav.hidden = data.operator?.role !== 'admin';
  const twoFaBadge = document.getElementById('twofa-status-badge');
  if (twoFaBadge) {
    const enforced = data.operator?.twoFaEnforced ?? true;
    twoFaBadge.textContent = enforced ? '2FA Enforced' : '2FA Off (Dev Bypass)';
    twoFaBadge.classList.toggle('badge-2fa-off', !enforced);
  }
}

export function getSelectedEnv(): string {
  return (document.getElementById('env-filter') as HTMLSelectElement | null)?.value ?? 'all';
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

export function showCommandDrawer(
  title: string,
  prereq: string,
  command: string,
  showContainerModes = false
): void {
  activeCommand = command;
  const panel = document.getElementById('connect-panel');
  if (!panel) return;

  const modeBar = document.getElementById('container-cmd-modes');
  if (modeBar && !showContainerModes) {
    modeBar.style.display = 'none';
  }

  document.getElementById('connect-title')!.textContent = title;
  document.getElementById('connect-prereq')!.textContent = prereq;
  document.getElementById('connect-snippet')!.textContent = command;

  panel.style.display = 'block';
  panel.style.borderColor = 'var(--rim-hover)';
  panel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
}

export function bindSharedShellEvents(
  getData: () => OverviewResponse | null,
  onRender: () => void
): void {
  document.getElementById('env-filter')?.addEventListener('change', onRender);
  window.addEventListener('kintsugi:repo-settings-changed', onRender);

  document.getElementById('close-connect')?.addEventListener('click', () => {
    const panel = document.getElementById('connect-panel');
    if (panel) panel.style.display = 'none';
  });

  document.getElementById('copy-snippet-btn')?.addEventListener('click', async (e) => {
    const btn = e.currentTarget as HTMLButtonElement;
    if (!activeCommand) return;
    await navigator.clipboard.writeText(activeCommand);
    const orig = btn.textContent;
    btn.textContent = '✓ Copied';
    setTimeout(() => {
      btn.textContent = orig;
    }, 1500);
  });

  document.getElementById('vscode-terminal-btn')?.addEventListener('click', () => {
    if (!activeCommand) return;
    window.location.href = buildVscodeTerminalUri(activeCommand);
  });

  // Mobile dock quick-actions available across all pages
  document.getElementById('dock-connect-btn')?.addEventListener('click', () => {
    const data = getData();
    const first = data?.clusters[0];
    if (first) {
      showCommandDrawer(`Connect to ${first.name}`, first.connectPrereq, first.connectCommand);
    }
  });

  document.getElementById('dock-logs-btn')?.addEventListener('click', () => {
    const data = getData();
    const containers = data?.dockerWatch?.containers ?? [];
    const first = containers[0];
    if (first) {
      showCommandDrawer(
        `Tail Logs — ${first.name}`,
        `Container ${first.id} (${first.image}) · ${first.status}`,
        first.logsCommand
      );
    }
  });
}