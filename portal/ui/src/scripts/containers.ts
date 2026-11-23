// portal/ui/src/scripts/containers.ts — Docker containers labelled kintsugi.watch=true.
import { fetchContainers, formatBytes, formatPorts, onViewChange, type DockerWatchReport, type WatchedContainer } from '../lib/api';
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

/** labelList shows kintsugi.* labels and folds the rest (compose metadata etc.) behind a toggle. */
function labelList(labels: [string, string][]) {
  if (labels.length === 0) return html`<span class="muted">—</span>`;
  const codes = (list: [string, string][]) => joinHtml(list.map(([k, v]) => html`<code>${k}=${v}</code>`), ' ');
  const ours = labels.filter(([k]) => k.startsWith('kintsugi.'));
  const other = labels.filter(([k]) => !k.startsWith('kintsugi.'));
  return html`
    ${ours.length > 0 ? codes(ours) : ''}
    ${other.length > 0 ? html`<details><summary class="muted">+${other.length} more</summary>${codes(other)}</details>` : ''}
  `;
}

const pct = (ratio: number) => (ratio > 0 && ratio < 0.01 ? '<1%' : `${Math.round(ratio * 100)}%`);
const rate = (bytesPerSec: number) => `${formatBytes(bytesPerSec)}/s`;

/** resources renders the latest CPU / memory / network / disk sample for a container. */
function resources(c: WatchedContainer) {
  const s = c.stats;
  if (!s) {
    return c.state === 'running' ? html`<span class="muted">Collecting…</span>` : html`<span class="muted">—</span>`;
  }
  const memory = s.memoryLimitBytes > 0
    ? `${formatBytes(s.memoryBytes)} / ${formatBytes(s.memoryLimitBytes)} (${pct(s.memoryBytes / s.memoryLimitBytes)})`
    : formatBytes(s.memoryBytes);
  if (s.partial) {
    return html`<div>Mem ${memory}</div><div class="muted">CPU and rates after the next sample…</div>`;
  }
  return html`
    <div>CPU ${s.cpuPercent.toFixed(1)}%</div>
    <div>Mem ${memory}</div>
    <div class="muted">Net ↓ ${rate(s.netRxPerSec)} ↑ ${rate(s.netTxPerSec)}</div>
    <div class="muted">Disk R ${rate(s.diskReadPerSec)} W ${rate(s.diskWritePerSec)} · ${s.pids} PIDs</div>
  `;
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
        ? html`<tr><td colspan="8" class="muted">No containers labelled <code>kintsugi.watch=true</code> (${r.totalScanned} containers on this host).</td></tr>`
        : html`<tr><td colspan="8" class="muted">Container data unavailable.</td></tr>`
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
          <td class="meta labels-cell">${labelList(labels)}</td>
          <td>
            ${pill(containerLabel(c), containerTone(c))}
            <div class="muted meta">${c.status}</div>
          </td>
          <td class="meta resources-cell">${resources(c)}</td>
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
