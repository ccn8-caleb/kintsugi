// portal/ui/src/scripts/clusters.ts — cluster inspector.
import { fetchOverview, getSelectedEnv, matchesEnv, onViewChange, type OverviewResponse } from '../lib/api';
import { showCommandDrawer } from '../lib/drawer';
import { html, setHtml } from '../lib/html';
import { clusterTone, pill } from '../lib/status';
import { buildVscodeFileUri } from '../lib/vscode';

let state: OverviewResponse | null = null;
let sortAsc = true;

function render(): void {
  if (!state) return;
  const data = state;

  (document.getElementById('grafana-global-link') as HTMLAnchorElement).href = `${data.grafanaBaseUrl}/explore`;

  const env = getSelectedEnv();
  const clusters = data.clusters
    .filter((c) => matchesEnv(c, env))
    .sort((a, b) => (sortAsc ? a.name.localeCompare(b.name) : b.name.localeCompare(a.name)));

  const tbody = document.getElementById('cluster-tbody')!;
  setHtml(
    tbody,
    clusters.map((c) => {
      const grafanaUrl = `${data.grafanaBaseUrl}/d/k8s-cluster?var-cluster=${encodeURIComponent(c.name)}`;
      return html`
        <tr>
          <td>
            <strong>${c.name}</strong>
            <div class="muted meta"><code>${c.overlayPath}</code></div>
          </td>
          <td>${c.environment}</td>
          <td>${c.k8sVersion}</td>
          <td>${c.nodes}</td>
          <td><code>${c.gitRevision}</code></td>
          <td>${pill(c.status, clusterTone(c.status))}</td>
          <td class="btn-row">
            <button type="button" class="btn-ceramic" data-connect="${c.name}">Connect CLI</button>
            <a href="${buildVscodeFileUri(c.overlayPath)}" class="btn-ceramic btn-subtle">VSCode ↗</a>
            <a href="${grafanaUrl}" target="_blank" rel="noreferrer" class="btn-ceramic btn-subtle">Grafana ↗</a>
          </td>
        </tr>
      `;
    })
  );

  tbody.querySelectorAll<HTMLButtonElement>('button[data-connect]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = data.clusters.find((x) => x.name === btn.dataset.connect);
      if (c) showCommandDrawer({ title: `Connect to ${c.name}`, detail: c.connectPrereq, command: c.connectCommand });
    });
  });
}

document.getElementById('sort-clusters-btn')?.addEventListener('click', () => {
  sortAsc = !sortAsc;
  render();
});

onViewChange(render);
fetchOverview().then((data) => {
  state = data;
  render();
});
