// portal/ui/src/scripts/containers.ts — Docker containers labelled kintsugi.watch=true.
import { fetchOverview, formatPorts, onViewChange, type OverviewResponse, type WatchedContainer } from '../lib/api';
import { showCommandDrawer } from '../lib/drawer';
import { html, joinHtml, setHtml } from '../lib/html';
import { containerTone, pill } from '../lib/status';

let state: OverviewResponse | null = null;

function openContainerCommands(c: WatchedContainer): void {
  const modes = {
    logs: c.logsCommand,
    stats: c.statsCommand ?? `docker stats --no-stream ${c.name}`,
    inspect: c.inspectCommand ?? `docker inspect ${c.name}`,
  };
  showCommandDrawer({
    title: `Container — ${c.name} (${c.id})`,
    detail: `Image: ${c.image} · Ports: ${formatPorts(c.ports)}`,
    command: modes.logs,
    modes,
  });
}

function render(): void {
  if (!state) return;
  const containers = state.dockerWatch?.containers ?? [];
  document.getElementById('docker-daemon-status')!.textContent =
    state.dockerWatch?.daemonStatus ?? `${containers.length} watched`;

  const tbody = document.getElementById('containers-detail-tbody')!;
  if (containers.length === 0) {
    setHtml(tbody, html`<tr><td colspan="7" class="muted">No containers with <code>kintsugi.watch=true</code> detected.</td></tr>`);
    return;
  }

  setHtml(
    tbody,
    containers.map((c) => {
      const labels = Object.entries(c.labels ?? {});
      return html`
        <tr>
          <td>
            <strong>${c.name}</strong>
            <div class="muted meta">ID: <code>${c.id}</code></div>
          </td>
          <td>${c.tier}</td>
          <td><code>${c.image}</code></td>
          <td class="mono meta">${formatPorts(c.ports)}</td>
          <td class="meta">
            ${labels.length > 0
              ? joinHtml(labels.map(([k, v]) => html`<code>${k}=${v}</code>`), ' ')
              : html`<span class="muted">—</span>`}
          </td>
          <td>
            ${pill(c.state, containerTone(c.state))}
            <div class="muted meta">${c.status}</div>
          </td>
          <td><button type="button" class="btn-ceramic" data-inspect-container="${c.name}">CLI &amp; Inspect</button></td>
        </tr>
      `;
    })
  );

  tbody.querySelectorAll<HTMLButtonElement>('button[data-inspect-container]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = containers.find((x) => x.name === btn.dataset.inspectContainer);
      if (c) openContainerCommands(c);
    });
  });
}

onViewChange(render);
fetchOverview().then((data) => {
  state = data;
  render();
});
