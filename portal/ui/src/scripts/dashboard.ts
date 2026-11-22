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
  createdAt: string;
}

interface OverviewResponse {
  operator: { email: string; role: string };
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
  auditLogs: AuditEntry[];
}

interface WatchedContainer {
  id: string;
  name: string;
  image: string;
  tier: string;
  state: string;
  status: string;
  logsCommand: string;
}

interface DockerWatchReport {
  daemonStatus: string;
  containers: WatchedContainer[];
}

interface OverviewResponse {
  operator: { email: string; role: string };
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
  auditLogs: AuditEntry[];
  dockerWatch?: DockerWatchReport;
}

let state: OverviewResponse | null = null;
let localRepoRoot = localStorage.getItem('kintsugi_repo_root') || '/Users/dev/kintsugi';

async function loadOverview() {
  const res = await fetch('/api/v1/overview');
  if (res.status === 401) {
    window.location.href = '/login';
    return;
  }
  state = (await res.json()) as OverviewResponse;
  render();
}

let activeCommand = '';

function showCommandDrawer(title: string, prereq: string, command: string) {
  activeCommand = command;
  const panel = document.getElementById('connect-panel')!;
  document.getElementById('connect-title')!.textContent = title;
  document.getElementById('connect-prereq')!.textContent = prereq;
  document.getElementById('connect-snippet')!.textContent = command;

  panel.style.display = 'block';
  panel.style.borderColor = 'var(--accent)';
  panel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  setTimeout(() => {
    panel.style.borderColor = 'var(--border)';
  }, 900);
}

document.getElementById('vscode-terminal-btn')?.addEventListener('click', () => {
  if (!activeCommand) return;
  window.location.href = `vscode://ccn8-caleb.kintsugi-bridge/terminal?cmd=${encodeURIComponent(activeCommand)}`;
});

function render() {
  if (!state) return;
  const current = state;
  const envFilter = (document.getElementById('env-filter') as HTMLSelectElement).value;

  document.getElementById('operator-badge')!.textContent = `${current.operator.email} (${current.operator.role})`;
  document.getElementById('stat-clusters')!.textContent = current.summary.clustersHealthy;
  document.getElementById('stat-gitops')!.textContent = current.summary.gitopsStatus;
  document.getElementById('stat-alerts')!.textContent = String(current.summary.activeAlerts);
  document.getElementById('stat-spend')!.textContent = `$${current.summary.monthlySpendUsd}/mo`;

  const globalGrafana = document.getElementById('grafana-global-link') as HTMLAnchorElement;
  globalGrafana.href = `${current.grafanaBaseUrl}/explore`;

  const filteredClusters = current.clusters.filter(
    (c) => envFilter === 'all' || c.environment === envFilter
  );

  const tbody = document.getElementById('cluster-tbody')!;
  tbody.innerHTML = filteredClusters
    .map((c) => {
      const vscodeUri = `vscode://file/${localRepoRoot.replace(/\/$/, '')}/${c.overlayPath}`;
      const grafanaUrl = `${current.grafanaBaseUrl}/d/k8s-cluster?var-cluster=${encodeURIComponent(c.name)}`;
      const pillClass = c.status === 'healthy' ? 'pill-ok' : 'pill-sleep';
      return `
        <tr>
          <td><strong>${c.name}</strong></td>
          <td>${c.environment}</td>
          <td>${c.k8sVersion}</td>
          <td>${c.nodes}</td>
          <td><code>${c.gitRevision}</code></td>
          <td><span class="pill ${pillClass}">${c.status}</span></td>
          <td class="btn-row">
            <button type="button" data-connect="${c.name}">Connect CLI</button>
            <a href="${vscodeUri}"><button type="button">VSCode</button></a>
            <a href="${grafanaUrl}" target="_blank" rel="noreferrer"><button type="button">Grafana ↗</button></a>
          </td>
        </tr>
      `;
    })
    .join('');

  tbody.querySelectorAll<HTMLButtonElement>('button[data-connect]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const cluster = current.clusters.find((x) => x.name === btn.dataset.connect);
      if (cluster) openConnectDrawer(cluster);
    });
  });

  const configsTbody = document.getElementById('configs-tbody')!;
  configsTbody.innerHTML = current.configs
    .filter((cfg) => envFilter === 'all' || cfg.environment === envFilter)
    .map((cfg) => `<tr><td><code>${cfg.key}</code></td><td>${cfg.environment}</td><td>${cfg.value}</td></tr>`)
    .join('');

  const secretsTbody = document.getElementById('secrets-tbody')!;
  secretsTbody.innerHTML = current.secrets
    .map(
      (sec) => `
      <tr>
        <td><code>${sec.key}</code></td>
        <td class="muted">${sec.vaultPath}</td>
        <td><span class="pill pill-ok">${sec.esoStatus}</span></td>
        <td><button type="button" data-rotate="${sec.key}">Rotate</button></td>
      </tr>
    `
    )
    .join('');

  secretsTbody.querySelectorAll<HTMLButtonElement>('button[data-rotate]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const key = btn.dataset.rotate!;
      const newValue = prompt(`Enter new secret value for ${key} (write-only; never stored in browser):`);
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

  const auditTbody = document.getElementById('audit-tbody')!;
  auditTbody.innerHTML = current.auditLogs
    .map(
      (a) => `
      <tr>
        <td class="muted">${new Date(a.createdAt).toLocaleString()}</td>
        <td>${a.actorEmail}</td>
        <td><code>${a.action}</code></td>
        <td><code>${a.target}</code></td>
        <td>${a.environment}</td>
      </tr>
    `
    )
    .join('');

  const daemonBadge = document.getElementById('docker-daemon-status');
    if (daemonBadge && current.dockerWatch) {
    daemonBadge.textContent = current.dockerWatch.daemonStatus;
    }

    const watchedTbody = document.getElementById('watched-containers-tbody');
  if (watchedTbody && current.dockerWatch) {
    watchedTbody.innerHTML = current.dockerWatch.containers
      .map(
        (c) => `
        <tr>
          <td><strong>${c.name}</strong></td>
          <td>${c.tier}</td>
          <td><code>${c.image}</code></td>
          <td><span class="pill ${c.state === 'running' ? 'pill-ok' : 'pill-sleep'}">${c.state}</span></td>
          <td class="muted">${c.status}</td>
          <td><button type="button" data-logs="${c.name}">Logs CLI</button></td>
        </tr>
      `
      )
      .join('');

    watchedTbody.querySelectorAll<HTMLButtonElement>('button[data-logs]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const container = current.dockerWatch?.containers.find((x) => x.name === btn.dataset.logs);
        if (!container) return;
        showCommandDrawer(
          `Tail Logs — ${container.name}`,
          `Container ${container.id} (${container.image}) · ${container.status}`,
          container.logsCommand
        );
      });
    });
  }
}

function openConnectDrawer(cluster: Cluster) {
  showCommandDrawer(
    `Connect to ${cluster.name}`,
    cluster.connectPrereq,
    cluster.connectCommand
  );
}

document.getElementById('env-filter')?.addEventListener('change', render);
document.getElementById('close-connect')?.addEventListener('click', () => {
  document.getElementById('connect-panel')!.style.display = 'none';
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
document.getElementById('vscode-root-btn')?.addEventListener('click', () => {
  const updated = prompt('Enter local path to your kintsugi repository:', localRepoRoot);
  if (updated) {
    localRepoRoot = updated;
    localStorage.setItem('kintsugi_repo_root', updated);
    render();
  }
});
document.getElementById('logout-btn')?.addEventListener('click', async () => {
  await fetch('/api/v1/auth/logout', { method: 'POST' });
  window.location.href = '/login';
});

loadOverview();