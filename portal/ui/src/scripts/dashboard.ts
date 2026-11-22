import { buildVscodeFileUri, buildVscodeTerminalUri } from '../lib/vscode';
import { openSecretRotateModal } from '../lib/modal';

interface Cluster {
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

interface ConfigItem {
  key: string;
  environment: string;
  value: string;
}

interface SecretMeta {
  key: string;
  vaultPath: string;
  esoStatus: string;
}

interface AuditEntry {
  id: string;
  actorEmail: string;
  action: string;
  target: string;
  environment: string;
  metadata?: {
    duration_ms?: number;
  };
  createdAt: string;
}

interface PortMapping {
  ip?: string;
  privatePort: number;
  publicPort?: number;
  type: string;
}

interface WatchedContainer {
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

interface DockerWatchReport {
  daemonStatus: string;
  totalScanned?: number;
  containers: WatchedContainer[];
}

interface TemplateCatalogItem {
  id: string;
  name: string;
  description: string;
  sourcePath: string;
}

interface PolicyFinding {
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

interface FleetSnapshot {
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

interface OverviewResponse {
  operator?: { email: string; role: string; twoFaEnforced?: boolean };
  twoFaEnforced?: boolean;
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
  watchedContainers?: WatchedContainer[];
  compliance?: {
    counts: {
      passing: number;
      drifted: number;
      violations: number;
    };
    findings: PolicyFinding[];
  };
  fleetSnapshots?: FleetSnapshot[];
}

const DEFAULT_TEMPLATES: TemplateCatalogItem[] = [
  {
    id: 'k8s-web-service',
    name: 'K8s Web Service',
    description: 'Non-root Deployment, ClusterIP Service, and Kustomize overlay base.',
    sourcePath: 'gitops/apps/bases',
  },
  {
    id: 'dockerfile-builder',
    name: 'Dockerfile Builder',
    description: 'Multi-stage distroless nonroot container build for Go & Astro services.',
    sourcePath: 'portal/Dockerfile',
  },
  {
    id: 'ci-cd-pipeline',
    name: 'CI/CD Pipeline',
    description: 'GitHub Actions workflow with kubeconform, flux diff, and Infracost checks.',
    sourcePath: '.github/workflows',
  },
];

let state: OverviewResponse | null = null;
let sortAsc = true;
let policyFilter: 'all' | 'issues' | 'pass' = 'all';
let activeCommand = '';

async function loadOverview(): Promise<void> {
  const res = await fetch('/api/v1/overview');
  if (res.status === 401) {
    window.location.href = '/login';
    return;
  }
  state = (await res.json()) as OverviewResponse;
  render();
}

function render(): void {
  if (!state) return;
  const current = state;
  const envSelect = document.getElementById('env-filter') as HTMLSelectElement | null;
  const envFilter = envSelect ? envSelect.value : 'all';

  const operatorEl = document.getElementById('operator-badge');
  if (operatorEl) {
    operatorEl.textContent = current.operator
      ? `${current.operator.email} (${current.operator.role})`
      : 'admin@kintsugi.local';
  }

  const twoFaBadge = document.getElementById('twofa-status-badge');
  if (twoFaBadge) {
    const enforced = current.operator?.twoFaEnforced ?? current.twoFaEnforced ?? true;
    twoFaBadge.textContent = enforced ? '2FA Enforced' : '2FA Off (Dev Bypass)';
    twoFaBadge.classList.toggle('badge-2fa-off', !enforced);
  }

  document.getElementById('stat-clusters')!.textContent = current.summary.clustersHealthy;
  document.getElementById('stat-gitops')!.textContent = current.summary.gitopsStatus;
  document.getElementById('stat-alerts')!.textContent = String(current.summary.activeAlerts);
  document.getElementById('stat-spend')!.textContent = `$${current.summary.monthlySpendUsd}/mo`;

  const globalGrafana = document.getElementById('grafana-global-link') as HTMLAnchorElement | null;
  if (globalGrafana) {
    globalGrafana.href = `${current.grafanaBaseUrl}/explore`;
  }

  // 1. Assigned Infrastructure Table
  const filteredClusters = current.clusters
    .filter((c) => envFilter === 'all' || c.environment === envFilter)
    .sort((a, b) => (sortAsc ? a.name.localeCompare(b.name) : b.name.localeCompare(a.name)));

  const tbody = document.getElementById('cluster-tbody');
  if (tbody) {
    tbody.innerHTML = filteredClusters
      .map((c) => {
        const vscodeUri = buildVscodeFileUri(c.overlayPath);
        const grafanaUrl = `${current.grafanaBaseUrl}/d/k8s-cluster?var-cluster=${encodeURIComponent(c.name)}`;
        const pillClass = c.status === 'healthy' ? 'pill-ok' : 'pill-sleep';
        const statusLabel = c.status === 'healthy' ? 'Active' : 'Sleeping';
        return `
          <tr>
            <td>
              <strong>☸ ${c.name}</strong>
              <div class="muted" style="font-size: 0.74rem;">${c.environment} · K8s ${c.k8sVersion} (${c.nodes}n)</div>
            </td>
            <td><span class="pill ${pillClass}">${statusLabel}</span></td>
            <td><code>${c.gitRevision}</code></td>
            <td>
              <div class="btn-row">
                <button type="button" class="btn-ceramic" data-connect="${c.name}">Connect CLI</button>
                <a href="${vscodeUri}" class="btn-ceramic">VSCode</a>
                <a href="${grafanaUrl}" target="_blank" rel="noreferrer" class="btn-ceramic btn-subtle">Grafana ↗</a>
              </div>
            </td>
          </tr>
        `;
      })
      .join('');

    tbody.querySelectorAll<HTMLButtonElement>('button[data-connect]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const cluster = current.clusters.find((x) => x.name === btn.dataset.connect);
        if (cluster) {
          showCommandDrawer(
            `Connect to ${cluster.name}`,
            cluster.connectPrereq,
            cluster.connectCommand
          );
        }
      });
    });
  }

  // 2. Self-Hosted Platform Containers (supports both dockerWatch and watchedContainers)
  const containers: WatchedContainer[] =
    current.dockerWatch?.containers ?? current.watchedContainers ?? [];
  const daemonBadge = document.getElementById('docker-daemon-status');
  if (daemonBadge) {
    daemonBadge.textContent =
      current.dockerWatch?.daemonStatus ?? `${containers.length} watched`;
  }

  const watchedGrid = document.getElementById('watched-containers-grid');
  if (watchedGrid) {
    if (containers.length === 0) {
      watchedGrid.innerHTML = `<p class="muted" style="grid-column: 1 / -1; margin: 0;">No containers labeled <code>kintsugi.watch=true</code> detected.</p>`;
    } else {
      watchedGrid.innerHTML = containers
        .map((c) => {
          const pillClass = c.state === 'running' ? 'pill-ok' : 'pill-sleep';
          const portSummary = formatPorts(c.ports);
          return `
            <div class="container-tile">
              <div class="container-tile-name">${c.name}</div>
              <span class="pill ${pillClass}">${c.tier} · ${c.state}</span>
              <div class="container-tile-meta" title="${c.image}">${c.status}</div>
              <div class="container-tile-meta mono">${portSummary}</div>
              <button type="button" class="btn-ceramic" data-inspect-container="${c.name}">CLI &amp; Inspect</button>
            </div>
          `;
        })
        .join('');

      watchedGrid.querySelectorAll<HTMLButtonElement>('button[data-inspect-container]').forEach((btn) => {
        btn.addEventListener('click', () => {
          const item = containers.find((x) => x.name === btn.dataset.inspectContainer);
          if (!item) return;

          const cmds: Record<'logs' | 'stats' | 'inspect', string> = {
            logs: item.logsCommand,
            stats: item.statsCommand ?? `docker stats --no-stream ${item.name}`,
            inspect: item.inspectCommand ?? `docker inspect ${item.name}`,
          };

          const modeBar = document.getElementById('container-cmd-modes');
          if (modeBar) {
            modeBar.style.display = 'flex';
            modeBar.querySelectorAll<HTMLButtonElement>('button[data-cmd-mode]').forEach((modeBtn) => {
              const mode = modeBtn.dataset.cmdMode as 'logs' | 'stats' | 'inspect' | undefined;
              if (!mode) return;
              modeBtn.classList.toggle('btn-subtle', mode !== 'logs');
              modeBtn.onclick = () => {
                modeBar.querySelectorAll<HTMLButtonElement>('button[data-cmd-mode]').forEach((b) => {
                  b.classList.toggle('btn-subtle', b !== modeBtn);
                });
                activeCommand = cmds[mode];
                document.getElementById('connect-snippet')!.textContent = activeCommand;
              };
            });
          }

          const labelEntries = Object.entries(item.labels ?? {})
            .map(([k, v]) => `${k}=${v}`)
            .join(', ');
          const detailLine = [
            `Image: ${item.image}`,
            `Ports: ${formatPorts(item.ports)}`,
            labelEntries ? `Labels: ${labelEntries}` : '',
          ]
            .filter(Boolean)
            .join(' · ');

          showCommandDrawer(
            `Container — ${item.name} (${item.id})`,
            detailLine,
            cmds.logs
          );
        });
      });
    }
  }

  function formatPorts(ports?: PortMapping[]): string {
  if (!ports || ports.length === 0) return 'no exposed ports';
  return ports
    .map((p) =>
      p.publicPort
        ? `${p.ip ? `${p.ip}:` : ''}${p.publicPort}→${p.privatePort}/${p.type}`
        : `${p.privatePort}/${p.type}`
    )
    .join(', ');
  }

  // 3. Configs & Secrets
  const configsTbody = document.getElementById('configs-tbody');
  if (configsTbody) {
    configsTbody.innerHTML = current.configs
      .filter((cfg) => envFilter === 'all' || cfg.environment === envFilter)
      .map(
        (cfg) =>
          `<tr><td><code>${cfg.key}</code></td><td>${cfg.environment}</td><td><code>${cfg.value}</code></td></tr>`
      )
      .join('');
  }

  const secretsTbody = document.getElementById('secrets-tbody');
  if (secretsTbody) {
    secretsTbody.innerHTML = current.secrets
      .map(
        (sec) => `
        <tr>
          <td>
            <code>${sec.key}</code>
            <div class="muted" style="font-size: 0.72rem;">${sec.vaultPath}</div>
          </td>
          <td><span class="pill pill-ok">${sec.esoStatus}</span></td>
          <td><button type="button" class="btn-ceramic" data-rotate="${sec.key}">Rotate</button></td>
        </tr>
      `
      )
      .join('');

    secretsTbody.querySelectorAll<HTMLButtonElement>('button[data-rotate]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const key = btn.dataset.rotate;
        if (!key) return;
        const secMeta = current.secrets.find((s) => s.key === key);
        const newValue = await openSecretRotateModal(key, secMeta?.vaultPath ?? 'vault');
        if (!newValue) return;

        const res = await fetch('/api/v1/secrets/rotate', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ key, value: newValue }),
        });
        if (res.ok) {
          await loadOverview();
        }
      });
    });
  }

  // 4. Immutable Audit Logs
  const auditTbody = document.getElementById('audit-tbody');
  if (auditTbody && current.auditLogs) {
    auditTbody.innerHTML = current.auditLogs
      .map((a) => {
        const isFailed = a.action === 'cli.run.failed';
        const isPassed = a.action === 'cli.run.passed';
        const pillClass = isFailed ? 'pill-fail' : isPassed ? 'pill-ok' : 'pill-sleep';
        const duration = a.metadata?.duration_ms ? ` (${a.metadata.duration_ms}ms)` : '';
        return `
          <tr>
            <td class="muted">${new Date(a.createdAt).toLocaleString()}</td>
            <td>${a.actorEmail}</td>
            <td><span class="pill ${pillClass}">${a.action}${duration}</span></td>
            <td><code>${a.target}</code></td>
          </tr>
        `;
      })
      .join('');
  }

  // 5. Centralized Template Catalog
  const catalogEl = document.getElementById('template-catalog-list');
  if (catalogEl) {
    catalogEl.innerHTML = DEFAULT_TEMPLATES.map((tpl) => {
      const uri = buildVscodeFileUri(tpl.sourcePath);
      return `
        <div class="template-card">
          <div class="template-card-head">
            <span>❐</span>
            <span>${tpl.name}</span>
          </div>
          <p>${tpl.description}</p>
          <a href="${uri}" class="btn-ceramic" style="width: 100%;">Open in VSCode ↗</a>
        </div>
      `;
    }).join('');
  }

  // 6. Fleet Alignment Snapshots
  const fleetTbody = document.getElementById('fleet-alignment-tbody');
  if (fleetTbody) {
    const snapshots = (current.fleetSnapshots ?? []).filter(
      (s) => envFilter === 'all' || s.environment === envFilter
    );

    if (snapshots.length === 0) {
      fleetTbody.innerHTML = `<tr><td colspan="6" class="muted">No fleet alignment snapshots recorded yet. Run <code>kintsugi-audit</code> or click <strong>Run Audit Scan</strong>.</td></tr>`;
    } else {
      fleetTbody.innerHTML = snapshots
        .map((s) => {
          const isAligned = s.alignmentState === 'aligned' && s.desiredRevision === s.observedRevision;
          const pillClass = isAligned
            ? 'pill-ok'
            : s.alignmentState === 'sleeping'
              ? 'pill-sleep'
              : 'pill-fail';
          return `
            <tr>
              <td><strong>${s.clusterName}</strong> <span class="muted">(K8s ${s.k8sVersion})</span></td>
              <td>${s.environment}</td>
              <td><code>${s.desiredRevision}</code></td>
              <td><code>${s.observedRevision}</code></td>
              <td><span class="pill ${pillClass}">${s.alignmentState}</span></td>
              <td class="muted">${new Date(s.recordedAt).toLocaleString()}</td>
            </tr>
          `;
        })
        .join('');
    }
  }

  // 7. Tagging & Label Policy Compliance
  const counts = current.compliance?.counts ?? { passing: 0, drifted: 0, violations: 0 };
  const passPill = document.getElementById('pill-policy-pass');
  const driftPill = document.getElementById('pill-policy-drift');
  const failPill = document.getElementById('pill-policy-fail');
  if (passPill) passPill.textContent = `${counts.passing} Passing`;
  if (driftPill) driftPill.textContent = `${counts.drifted} Drift`;
  if (failPill) failPill.textContent = `${counts.violations} Violations`;

  const findingsTbody = document.getElementById('policy-findings-tbody');
  if (findingsTbody) {
    const filteredFindings = (current.compliance?.findings ?? []).filter((f) => {
      if (envFilter !== 'all' && f.environment !== envFilter) return false;
      if (policyFilter === 'issues') return f.status !== 'pass';
      if (policyFilter === 'pass') return f.status === 'pass';
      return true;
    });

    if (filteredFindings.length === 0) {
      findingsTbody.innerHTML = `<tr><td colspan="5" class="muted">No policy findings match the current filter.</td></tr>`;
    } else {
      findingsTbody.innerHTML = filteredFindings
        .map((f) => {
          const pillClass =
            f.status === 'pass' ? 'pill-ok' : f.status === 'drift' ? 'pill-sleep' : 'pill-fail';
          const missingText =
            f.missingKeys && f.missingKeys.length > 0
              ? f.missingKeys.map((k) => `<code>${k}</code>`).join(', ')
              : '<span class="muted">—</span>';

          // File-based findings (gitops_manifest / terraform_file) get a direct VSCode link
          const isRepoFile = f.resourceKind === 'gitops_manifest' || f.resourceKind === 'terraform_file';
          const actionHtml = isRepoFile
            ? `<a href="${buildVscodeFileUri(f.resourceName)}" class="btn-ceramic">Open in VSCode ↗</a>`
            : `<span class="muted">${f.source}</span>`;

          return `
            <tr>
              <td>
                <code>${f.resourceName}</code>
                <div class="muted" style="font-size: 0.72rem;">${f.resourceKind} · ${f.environment}</div>
              </td>
              <td><code>${f.ruleId}</code></td>
              <td><span class="pill ${pillClass}">${f.status}</span></td>
              <td>${missingText}</td>
              <td>${actionHtml}</td>
            </tr>
          `;
        })
        .join('');
    }
  }
}

function showCommandDrawer(title: string, prereq: string, command: string): void {
  activeCommand = command;
  const panel = document.getElementById('connect-panel');
  if (!panel) return;

  document.getElementById('connect-title')!.textContent = title;
  document.getElementById('connect-prereq')!.textContent = prereq;
  document.getElementById('connect-snippet')!.textContent = command;

  panel.style.display = 'block';
  panel.style.borderColor = 'var(--rim-hover)';
  panel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
}

// Navigation & Mobile Drawer
const sidebar = document.getElementById('app-sidebar');
const backdrop = document.getElementById('drawer-backdrop');

function closeMobileDrawer(): void {
  sidebar?.classList.remove('open');
  backdrop?.classList.remove('open');
}

document.getElementById('mobile-menu-btn')?.addEventListener('click', () => {
  sidebar?.classList.toggle('open');
  backdrop?.classList.toggle('open');
});

backdrop?.addEventListener('click', closeMobileDrawer);

document.querySelectorAll<HTMLButtonElement>('.nav-item[data-nav]').forEach((btn) => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('.nav-item').forEach((n) => n.classList.remove('active'));
    btn.classList.add('active');
    closeMobileDrawer();

    const target = btn.dataset.nav;
    if (target === 'overview') {
      window.scrollTo({ top: 0, behavior: 'smooth' });
      return;
    }
    document.getElementById(`sec-${target}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  });
});

document.getElementById('env-filter')?.addEventListener('change', render);

// Re-render all vscode://file/ links when Local Path or Host OS changes in index.astro
window.addEventListener('kintsugi:repo-settings-changed', render);

document.getElementById('close-connect')?.addEventListener('click', () => {
  const panel = document.getElementById('connect-panel');
  if (panel) panel.style.display = 'none';
});

// Controls & Mobile Thumb Dock
document.getElementById('env-filter')?.addEventListener('change', render);
document.getElementById('sort-clusters-btn')?.addEventListener('click', () => {
  sortAsc = !sortAsc;
  render();
});

document.getElementById('close-connect')?.addEventListener('click', () => {
  const panel = document.getElementById('connect-panel');
  if (panel) panel.style.display = 'none';
});

document.getElementById('copy-snippet-btn')?.addEventListener('click', async (e) => {
  const btn = e.currentTarget as HTMLButtonElement;
  const cmd = document.getElementById('connect-snippet')?.textContent || '';
  await navigator.clipboard.writeText(cmd);
  const original = btn.textContent;
  btn.textContent = '✓ Copied';
  setTimeout(() => {
    btn.textContent = original;
  }, 1500);
});

document.getElementById('vscode-terminal-btn')?.addEventListener('click', () => {
  if (!activeCommand) return;
  window.location.href = buildVscodeTerminalUri(activeCommand);
});

document.getElementById('logout-btn')?.addEventListener('click', async () => {
  await fetch('/api/v1/auth/logout', { method: 'POST' });
  window.location.href = '/login';
});

document.getElementById('dock-connect-btn')?.addEventListener('click', () => {
  const first = state?.clusters[0];
  if (first) {
    showCommandDrawer(`Connect to ${first.name}`, first.connectPrereq, first.connectCommand);
  }
});

document.getElementById('dock-logs-btn')?.addEventListener('click', () => {
  const containers = state?.dockerWatch?.containers ?? state?.watchedContainers ?? [];
  const first = containers[0];
  if (first) {
    showCommandDrawer(`Tail Logs — ${first.name}`, `${first.image} · ${first.status}`, first.logsCommand);
  } else {
    document.getElementById('sec-containers')?.scrollIntoView({ behavior: 'smooth' });
  }
});

document.querySelectorAll<HTMLButtonElement>('button[data-policy-filter]').forEach((btn) => {
  btn.addEventListener('click', () => {
    const next = btn.dataset.policyFilter as 'all' | 'issues' | 'pass' | undefined;
    if (!next) return;
    policyFilter = next;
    document.querySelectorAll<HTMLButtonElement>('button[data-policy-filter]').forEach((b) => {
      b.classList.toggle('btn-subtle', b !== btn);
    });
    render();
  });
});

document.getElementById('run-audit-btn')?.addEventListener('click', async (e) => {
  const btn = e.currentTarget as HTMLButtonElement;
  const original = btn.textContent;
  btn.disabled = true;
  btn.textContent = 'Scanning...';

  try {
    const res = await fetch('/api/v1/audit/run', { method: 'POST' });
    if (res.ok) {
      await loadOverview();
    }
  } finally {
    btn.disabled = false;
    btn.textContent = original;
  }
});

loadOverview();