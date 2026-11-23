// portal/ui/src/scripts/overview.ts — the Control Tower summary page.
import { fetchMe, fetchOverview, getSelectedEnv, matchesEnv, onViewChange, type OverviewResponse } from '../lib/api';
import { fetchDashboard, openDashboardSettings, renderSummaryCards, type Dashboard } from '../lib/dashboard';
import { showCommandDrawer } from '../lib/drawer';
import { html, setHtml } from '../lib/html';
import { alignmentTone, clusterTone, containerShortLabel, containerTone, daemonLabel, daemonTone, pill } from '../lib/status';
import { buildVscodeFileUri } from '../lib/vscode';

let state: OverviewResponse | null = null;

const byId = (id: string) => document.getElementById(id)!;

function render(): void {
  if (!state) return;
  const data = state;
  const env = getSelectedEnv();

  // Clusters
  const clusterTbody = byId('cluster-tbody');
  setHtml(
    clusterTbody,
    data.clusters
      .filter((c) => matchesEnv(c, env))
      .map(
        (c) => html`
          <tr>
            <td><strong>${c.name}</strong> <span class="muted">(${c.environment})</span></td>
            <td>${pill(c.status, clusterTone(c.status))}</td>
            <td><code>${c.gitRevision}</code></td>
            <td class="btn-row">
              <button type="button" class="btn-ceramic" data-connect="${c.name}">Connect</button>
              <a href="${buildVscodeFileUri(c.overlayPath)}" class="btn-ceramic btn-subtle">VSCode ↗</a>
            </td>
          </tr>
        `
      )
  );
  clusterTbody.querySelectorAll<HTMLButtonElement>('button[data-connect]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = data.clusters.find((x) => x.name === btn.dataset.connect);
      if (c) showCommandDrawer({ title: `Connect to ${c.name}`, detail: c.connectPrereq, command: c.connectCommand });
    });
  });

  // Compliance counts and fleet alignment
  const counts = data.compliance?.counts ?? { passing: 0, drifted: 0, violations: 0 };
  byId('pill-policy-pass').textContent = `${counts.passing} Passing`;
  byId('pill-policy-drift').textContent = `${counts.drifted} Drift`;
  byId('pill-policy-fail').textContent = `${counts.violations} Violations`;

  const snapshots = (data.fleetSnapshots ?? []).filter((s) => matchesEnv(s, env));
  setHtml(
    byId('ov-fleet-tbody'),
    snapshots.length === 0
      ? html`<tr><td colspan="4" class="muted">No alignment snapshots yet. <a href="/audits">Run an audit scan →</a></td></tr>`
      : snapshots.map(
          (s) => html`
            <tr>
              <td><strong>${s.clusterName}</strong></td>
              <td><code>${s.desiredRevision}</code></td>
              <td><code>${s.observedRevision}</code></td>
              <td>${pill(s.alignmentState, alignmentTone(s))}</td>
            </tr>
          `
        )
  );

  // Watched containers
  const watch = data.dockerWatch;
  const containers = watch?.containers ?? [];
  setHtml(byId('docker-daemon-status'), watch ? pill(daemonLabel(watch), daemonTone(watch.daemon)) : '');
  const grid = byId('watched-containers-grid');
  setHtml(
    grid,
    containers.map(
      (c) => html`
        <div class="container-tile">
          <div class="container-tile-name">${c.name}</div>
          <div class="container-tile-meta">${c.tier}</div>
          ${pill(containerShortLabel(c), containerTone(c))}
          <button type="button" class="btn-ceramic" data-logs="${c.name}">Logs CLI</button>
        </div>
      `
    )
  );
  if (watch && watch.daemon.state !== 'connected') {
    setHtml(grid, html`<p class="muted">Docker ${watch.daemon.state}: ${watch.daemon.message}</p>`);
  } else if (containers.length === 0) {
    setHtml(grid, html`<p class="muted">No containers labelled <code>kintsugi.watch=true</code>.</p>`);
  }
  grid.querySelectorAll<HTMLButtonElement>('button[data-logs]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = containers.find((x) => x.name === btn.dataset.logs);
      if (c) showCommandDrawer({ title: `Tail Logs — ${c.name}`, detail: `${c.image} · ${c.status}`, command: c.logsCommand });
    });
  });

  // Latest audit entries
  setHtml(
    byId('audit-tbody'),
    (data.auditLogs ?? []).slice(0, 5).map(
      (a) => html`
        <tr>
          <td class="muted">${new Date(a.createdAt).toLocaleString()}</td>
          <td>${a.actorEmail}</td>
          <td><code>${a.action}</code></td>
          <td><code>${a.target}</code></td>
        </tr>
      `
    )
  );
}

// ---- Summary cards (chosen per user; see lib/dashboard.ts) ----

let dashboard: Dashboard | null = null;

async function loadSummary(): Promise<void> {
  const r = await fetchDashboard();
  if (!r.ok) {
    setHtml(byId('summary-cards'), html`<p class="form-error summary-empty">Could not load the summary: ${r.error ?? 'unknown error'}</p>`);
    return;
  }
  dashboard = r.data;
  renderSummaryCards(byId('summary-cards'), dashboard.cards);
}

byId('customize-summary-btn').addEventListener('click', async () => {
  if (!dashboard) return;
  const updated = await openDashboardSettings(dashboard, await fetchMe());
  if (updated) {
    dashboard = updated;
    renderSummaryCards(byId('summary-cards'), dashboard.cards);
  }
});

onViewChange(render);
loadSummary();
fetchOverview().then((data) => {
  state = data;
  render();
});
// Keep the numbers current while the page is open.
setInterval(() => {
  if (document.visibilityState === 'visible') loadSummary();
}, 60_000);
