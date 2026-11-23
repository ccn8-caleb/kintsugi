// portal/ui/src/scripts/containers.ts — Docker containers labelled kintsugi.watch=true.
import { fetchContainers, formatPorts, onViewChange, type DockerWatchReport, type WatchedContainer } from '../lib/api';
import { showCommandDrawer } from '../lib/drawer';
import { html, joinHtml, setHtml } from '../lib/html';
import { containerLabel, containerTone, daemonLabel, daemonTone, pill } from '../lib/status';

let report: DockerWatchReport | null = null;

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
  if (!report) return;
  const r = report;
  const connected = r.daemon.state === 'connected';

  setHtml(document.getElementById('docker-daemon-status')!, pill(daemonLabel(r), daemonTone(r.daemon)));
  const message = document.getElementById('docker-daemon-message')!;
  message.hidden = connected;
  message.textContent = connected ? '' : `Can't read containers from Docker (${r.daemon.state}): ${r.daemon.message}`;

  const tbody = document.getElementById('containers-detail-tbody')!;
  if (r.containers.length === 0) {
    setHtml(
      tbody,
      connected
        ? html`<tr><td colspan="7" class="muted">No containers labelled <code>kintsugi.watch=true</code> (${r.totalScanned} containers on this host).</td></tr>`
        : html`<tr><td colspan="7" class="muted">Container data unavailable.</td></tr>`
    );
    return;
  }

  setHtml(
    tbody,
    r.containers.map((c) => {
      const labels = Object.entries(c.labels ?? {});
      return html`
        <tr>
          <td>
            <strong>${c.name}</strong>
            <div class="muted meta">
              ID: <code>${c.id}</code>${c.composeProject ? html` · compose: <code>${c.composeProject}</code>` : ''}
            </div>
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
            ${pill(containerLabel(c), containerTone(c))}
            <div class="muted meta">${c.status}</div>
          </td>
          <td><button type="button" class="btn-ceramic" data-inspect-container="${c.name}">CLI &amp; Inspect</button></td>
        </tr>
      `;
    })
  );

  tbody.querySelectorAll<HTMLButtonElement>('button[data-inspect-container]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const c = r.containers.find((x) => x.name === btn.dataset.inspectContainer);
      if (c) openContainerCommands(c);
    });
  });
}

async function load(): Promise<void> {
  report = await fetchContainers();
  render();
}

onViewChange(render);
load();
// Container state changes on its own; refresh while the page is visible.
setInterval(() => {
  if (document.visibilityState === 'visible') load();
}, 15_000);
