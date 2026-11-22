import {
  bindSharedShellEvents,
  fetchOverview,
  getSelectedEnv,
  showCommandDrawer,
  type OverviewResponse,
} from '../lib/api';
import { buildVscodeFileUri } from '../lib/vscode';

let state: OverviewResponse | null = null;

function render(): void {
  if (!state) return;
  const current = state;
  const envFilter = getSelectedEnv();

  document.getElementById('stat-clusters')!.textContent = current.summary.clustersHealthy;
  document.getElementById('stat-gitops')!.textContent = current.summary.gitopsStatus;
  document.getElementById('stat-alerts')!.textContent = String(current.summary.activeAlerts);
  document.getElementById('stat-spend')!.textContent = `$${current.summary.monthlySpendUsd}/mo`;

  // Clusters
  const filteredClusters = current.clusters.filter(
    (c) => envFilter === 'all' || c.environment === envFilter
  );
  const clusterTbody = document.getElementById('cluster-tbody')!;
  clusterTbody.innerHTML = filteredClusters
    .map((c) => {
      const pillClass = c.status === 'healthy' ? 'pill-ok' : 'pill-sleep';
      return `
        <tr>
          <td><strong>${c.name}</strong> <span class="muted">(${c.environment})</span></td>
          <td><span class="pill ${pillClass}">${c.status}</span></td>
          <td><code>${c.gitRevision}</code></td>
          <td class="btn-row">
            <button type="button" class="btn-ceramic" data-connect="${c.name}">Connect</button>
            <a href="${buildVscodeFileUri(c.overlayPath)}" class="btn-ceramic btn-subtle">VSCode ↗</a>
          </td>
        </tr>
      `;
    })
    .join('');

  clusterTbody.querySelectorAll<HTMLButtonElement>('button[data-connect]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = current.clusters.find((x) => x.name === btn.dataset.connect);
      if (c) showCommandDrawer(`Connect to ${c.name}`, c.connectPrereq, c.connectCommand);
    });
  });

  // Compliance pills & Fleet Alignment
  const counts = current.compliance?.counts ?? { passing: 0, drifted: 0, violations: 0 };
  document.getElementById('pill-policy-pass')!.textContent = `${counts.passing} Passing`;
  document.getElementById('pill-policy-drift')!.textContent = `${counts.drifted} Drift`;
  document.getElementById('pill-policy-fail')!.textContent = `${counts.violations} Violations`;

  const fleetTbody = document.getElementById('ov-fleet-tbody')!;
  const snapshots = (current.fleetSnapshots ?? []).filter(
    (s) => envFilter === 'all' || s.environment === envFilter
  );
  fleetTbody.innerHTML =
    snapshots.length === 0
      ? `<tr><td colspan="4" class="muted">No alignment snapshots yet. <a href="/audits">Run an audit scan →</a></td></tr>`
      : snapshots
          .map((s) => {
            const pillClass = s.alignmentState === 'aligned' ? 'pill-ok' : 'pill-fail';
            return `
              <tr>
                <td><strong>${s.clusterName}</strong></td>
                <td><code>${s.desiredRevision}</code></td>
                <td><code>${s.observedRevision}</code></td>
                <td><span class="pill ${pillClass}">${s.alignmentState}</span></td>
              </tr>
            `;
          })
          .join('');

  // Watched Containers
  const containers = current.dockerWatch?.containers ?? current.watchedContainers ?? [];
  document.getElementById('docker-daemon-status')!.textContent =
    current.dockerWatch?.daemonStatus ?? `${containers.length} watched`;
  const grid = document.getElementById('watched-containers-grid')!;
  grid.innerHTML = containers
    .map(
      (c) => `
      <div class="container-tile">
        <div class="container-tile-name">${c.name}</div>
        <span class="pill ${c.state === 'running' ? 'pill-ok' : 'pill-sleep'}">${c.tier} · ${c.state}</span>
        <button type="button" class="btn-ceramic" data-logs="${c.name}">Logs CLI</button>
      </div>
    `
    )
    .join('');

  grid.querySelectorAll<HTMLButtonElement>('button[data-logs]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = containers.find((x) => x.name === btn.dataset.logs);
      if (c) showCommandDrawer(`Tail Logs — ${c.name}`, `${c.image} · ${c.status}`, c.logsCommand);
    });
  });

  // Latest 5 Audits
  const auditTbody = document.getElementById('audit-tbody')!;
  auditTbody.innerHTML = (current.auditLogs ?? [])
    .slice(0, 5)
    .map(
      (a) => `
      <tr>
        <td class="muted">${new Date(a.createdAt).toLocaleString()}</td>
        <td>${a.actorEmail}</td>
        <td><code>${a.action}</code></td>
        <td><code>${a.target}</code></td>
      </tr>
    `
    )
    .join('');
}

bindSharedShellEvents(() => state, render);
fetchOverview().then((data) => {
  state = data;
  render();
});