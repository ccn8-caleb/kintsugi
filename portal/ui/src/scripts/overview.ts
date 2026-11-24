// portal/ui/src/scripts/overview.ts — the Control Tower summary page.
import { fetchMe, fetchOverview, getSelectedEnv, matchesEnv, onViewChange, type OverviewResponse } from '../lib/api';
import { fetchDashboard, openDashboardSettings, renderSummaryCards, type Dashboard } from '../lib/dashboard';
import { showCommandDrawer } from '../lib/drawer';
import { environmentName } from '../lib/environments';
import { html, setHtml } from '../lib/html';
import {
  alignmentTone,
  byContainerUrgency,
  clusterTone,
  CONTAINER_ICON_LIMIT,
  containerLabel,
  containerSummary,
  containerTone,
  daemonLabel,
  daemonTone,
  pill,
  type Tone,
} from '../lib/status';
import type { WatchedContainer } from '../lib/api';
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

  // Watched containers: one icon each, or a summary plus only the ones needing attention.
  const watch = data.dockerWatch;
  const allContainers = watch?.containers ?? [];
  const containers = byContainerUrgency(allContainers.filter((c) => matchesEnv(c, env)));
  setHtml(byId('docker-daemon-status'), watch ? pill(daemonLabel(watch), daemonTone(watch.daemon)) : '');
  const grid = byId('watched-containers-grid');
  const summary = byId('watched-containers-summary');
  const collapsed = containers.length > CONTAINER_ICON_LIMIT;
  summary.hidden = !collapsed;
  summary.textContent = collapsed ? containerSummary(containers) : '';
  if (watch && watch.daemon.state !== 'connected') {
    setHtml(grid, html`<p class="muted">Docker ${watch.daemon.state}: ${watch.daemon.message}</p>`);
  } else if (allContainers.length === 0) {
    setHtml(grid, html`<p class="muted">No containers labelled <code>kintsugi.watch=true</code>.</p>`);
  } else if (containers.length === 0) {
    setHtml(grid, html`<p class="muted">No watched containers in ${environmentName(env)}.</p>`);
  } else {
    setHtml(grid, (collapsed ? containers.filter((c) => containerTone(c) !== 'ok') : containers).map(containerIcon));
  }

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

/** Overview icon: fill shows the state, the ring shows the healthcheck; links to the container's details. */
function containerIcon(c: WatchedContainer) {
  const tone: Tone = containerTone(c);
  const stopped = c.state === 'exited' || c.state === 'dead';
  const label = `${c.name}: ${containerLabel(c)}`;
  return html`
    <a
      class="container-icon tone-${tone} health-${c.health ?? 'none'}${stopped ? ' is-stopped' : ''}"
      href="/containers?container=${encodeURIComponent(c.name)}"
      title="${label}"
      aria-label="${label}"
    >
      <span class="container-icon-dot" aria-hidden="true">${c.name.charAt(0).toUpperCase()}</span>
      <span class="container-icon-name" aria-hidden="true">${c.name}</span>
    </a>
  `;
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
