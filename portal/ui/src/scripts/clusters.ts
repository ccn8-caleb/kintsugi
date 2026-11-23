// portal/ui/src/scripts/clusters.ts
import {
  bindSharedShellEvents,
  fetchOverview,
  getSelectedEnv,
  showCommandDrawer,
  type OverviewResponse,
} from '../lib/api';
import { html, setHtml } from '../lib/html';
import { buildVscodeFileUri } from '../lib/vscode';

let state: OverviewResponse | null = null;
let sortAsc = true;

function render(): void {
  if (!state) return;
  const current = state;
  const envFilter = getSelectedEnv();

  const globalGrafana = document.getElementById('grafana-global-link') as HTMLAnchorElement;
  globalGrafana.href = `${current.grafanaBaseUrl}/explore`;

  const filtered = current.clusters
    .filter((c) => envFilter === 'all' || c.environment === envFilter)
    .sort((a, b) => (sortAsc ? a.name.localeCompare(b.name) : b.name.localeCompare(a.name)));

  const tbody = document.getElementById('cluster-tbody')!;
  setHtml(
    tbody,
    filtered.map((c) => {
      const vscodeUri = buildVscodeFileUri(c.overlayPath);
      const grafanaUrl = `${current.grafanaBaseUrl}/d/k8s-cluster?var-cluster=${encodeURIComponent(c.name)}`;
      const pillClass = c.status === 'healthy' ? 'pill-ok' : 'pill-sleep';
      return html`
        <tr>
          <td>
            <strong>${c.name}</strong>
            <div class="muted" style="font-size: 0.72rem;"><code>${c.overlayPath}</code></div>
          </td>
          <td>${c.environment}</td>
          <td>${c.k8sVersion}</td>
          <td>${c.nodes}</td>
          <td><code>${c.gitRevision}</code></td>
          <td><span class="pill ${pillClass}">${c.status}</span></td>
          <td class="btn-row">
            <button type="button" class="btn-ceramic" data-connect="${c.name}">Connect CLI</button>
            <a href="${vscodeUri}" class="btn-ceramic btn-subtle">VSCode ↗</a>
            <a href="${grafanaUrl}" target="_blank" rel="noreferrer" class="btn-ceramic btn-subtle">Grafana ↗</a>
          </td>
        </tr>
      `;
    })
  );

  tbody.querySelectorAll<HTMLButtonElement>('button[data-connect]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = current.clusters.find((x) => x.name === btn.dataset.connect);
      if (c) showCommandDrawer(`Connect to ${c.name}`, c.connectPrereq, c.connectCommand);
    });
  });
}

document.getElementById('sort-clusters-btn')?.addEventListener('click', () => {
  sortAsc = !sortAsc;
  render();
});

bindSharedShellEvents(() => state, render);
fetchOverview().then((data) => {
  state = data;
  render();
});
