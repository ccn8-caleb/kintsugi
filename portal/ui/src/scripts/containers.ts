// portal/ui/src/scripts/containers.ts — Docker containers labelled kintsugi.watch=true.
// The table shows a summary per container; Details opens everything else in a modal.
import {
  fetchContainers,
  formatBytes,
  formatPorts,
  getSelectedEnv,
  grafanaContainerLink,
  matchesEnv,
  onViewChange,
  type ContainersReport,
  type WatchedContainer,
} from '../lib/api';
import { environmentName, envTag } from '../lib/environments';
import { showCommandDrawer } from '../lib/drawer';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openInfoModal, type InfoModal } from '../lib/modal';
import { containerLabel, containerTone, daemonLabel, daemonTone, pill } from '../lib/status';

const REFRESH_MS = 15_000;

let report: ContainersReport | null = null;
/** The details modal, while open, so refreshes can update it. */
let details: { name: string; modal: InfoModal } | null = null;

const pct = (ratio: number) => (ratio > 0 && ratio < 0.01 ? '<1%' : `${Math.round(ratio * 100)}%`);
const rate = (bytesPerSec: number) => `${formatBytes(bytesPerSec)}/s`;
const muted = (text: string) => html`<span class="muted">${text}</span>`;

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

function grafanaLink(c: WatchedContainer, r: ContainersReport): SafeHtml {
  return html`<a class="btn-ceramic btn-subtle" data-grafana-container="${c.name}"
    href="${grafanaContainerLink(r.grafanaDashboardUrl, c.name)}" target="_blank" rel="noreferrer"
    title="CPU, memory, network and disk history in Grafana">Grafana&nbsp;↗</a>`;
}

// ---------- table ----------

/** cpuCell / memoryCell: the latest sample, or why there is none yet. */
function cpuCell(c: WatchedContainer): SafeHtml {
  const s = c.stats;
  if (!s) return c.state === 'running' ? muted('collecting…') : muted('—');
  if (s.partial) return muted('next sample');
  return html`${s.cpuPercent.toFixed(1)}%`;
}

function memoryCell(c: WatchedContainer): SafeHtml {
  const s = c.stats;
  if (!s) return c.state === 'running' ? muted('collecting…') : muted('—');
  return html`${formatBytes(s.memoryBytes)}`;
}

function row(c: WatchedContainer, r: ContainersReport): SafeHtml {
  const context = [c.composeProject, c.tier].filter(Boolean).join(' · ');
  return html`
    <tr>
      <td>
        <button type="button" class="link-button" data-details="${c.name}" title="Show details">${c.name}</button>
        ${context || c.environment ? html`<div class="muted meta">${envTag(c.environment)}${c.environment && context ? ' · ' : ''}${context}</div>` : ''}
      </td>
      <td class="wrap-cell"><code>${c.image}</code></td>
      <td>
        ${pill(containerLabel(c), containerTone(c))}
        <div class="muted meta">${c.status}</div>
      </td>
      <td class="num">${cpuCell(c)}</td>
      <td class="num">${memoryCell(c)}</td>
      <td>
        <div class="btn-row nowrap">
          <button type="button" class="btn-ceramic" data-details="${c.name}">Details</button>
          ${grafanaLink(c, r)}
        </div>
      </td>
    </tr>
  `;
}

// ---------- details modal ----------

function stat(label: string, value: SafeHtml | string, hint?: string): SafeHtml {
  return html`<div class="stat-item"><dt>${label}</dt><dd>${value}</dd>${hint ? html`<div class="muted meta">${hint}</div>` : ''}</div>`;
}

function resourcesSection(c: WatchedContainer): SafeHtml {
  const s = c.stats;
  if (!s) {
    const why = c.state === 'running' ? 'The first sample arrives within 15 seconds.' : 'Only running containers are sampled.';
    return html`<section class="detail-section"><h4>Resources</h4><p class="muted">${why}</p></section>`;
  }
  const waiting = s.partial ? muted('next sample') : null;
  // Without a memory limit, Docker reports the host's memory as the limit, so say "available".
  const memoryHint = s.memoryLimitBytes > 0 ? `${pct(s.memoryBytes / s.memoryLimitBytes)} of ${formatBytes(s.memoryLimitBytes)} available` : undefined;
  const sampled = new Date(s.sampledAt).toLocaleTimeString();
  return html`
    <section class="detail-section">
      <h4>Resources</h4>
      <dl class="stat-grid">
        ${stat('CPU', waiting ?? `${s.cpuPercent.toFixed(1)}%`, '100% = one core')}
        ${stat('Memory', formatBytes(s.memoryBytes), memoryHint)}
        ${stat('Network', waiting ?? html`↓ ${rate(s.netRxPerSec)}<br />↑ ${rate(s.netTxPerSec)}`)}
        ${stat('Disk I/O', waiting ?? html`R ${rate(s.diskReadPerSec)}<br />W ${rate(s.diskWritePerSec)}`)}
        ${stat('Processes', String(s.pids))}
      </dl>
      <p class="muted meta">Sampled at ${sampled}, every 15 seconds. Memory excludes reclaimable page cache, like <code>docker stats</code>.</p>
    </section>
  `;
}

function kv(label: string, value: SafeHtml | string | undefined): SafeHtml {
  return value ? html`<dt>${label}</dt><dd>${value}</dd>` : html``;
}

function containerSection(c: WatchedContainer): SafeHtml {
  const created = c.createdAt ? new Date(c.createdAt).toLocaleString() : undefined;
  return html`
    <section class="detail-section">
      <h4>Container</h4>
      <dl class="kv">
        ${kv('ID', html`<code>${c.id}</code>`)}
        ${kv('Image', html`<code>${c.image}</code>`)}
        ${kv('Compose project', c.composeProject ? html`<code>${c.composeProject}</code>` : undefined)}
        ${kv('Environment', c.environment ? envTag(c.environment) : html`<span class="muted">none (set a <code>kintsugi.env</code> label or map its Compose project in Settings)</span>`)}
        ${kv('Tier', c.tier)}
        ${kv('Created', created)}
        ${kv('Health check', c.health ?? 'none')}
        ${kv('Exit code', c.exitCode !== undefined ? String(c.exitCode) : undefined)}
        ${kv('Ports', html`<span class="mono">${formatPorts(c.ports)}</span>`)}
      </dl>
    </section>
  `;
}

function labelsSection(c: WatchedContainer): SafeHtml {
  // kintsugi.* labels first, then the rest (mostly Compose metadata), each alphabetically.
  const labels = Object.entries(c.labels ?? {}).sort(([a], [b]) => {
    const ka = a.startsWith('kintsugi.') ? 0 : 1;
    const kb = b.startsWith('kintsugi.') ? 0 : 1;
    return ka - kb || a.localeCompare(b);
  });
  if (labels.length === 0) return html`<section class="detail-section"><h4>Labels</h4><p class="muted">None.</p></section>`;
  return html`
    <section class="detail-section">
      <h4>Labels (${labels.length})</h4>
      <div class="label-table">
        <table>
          <tbody>
            ${labels.map(([k, v]) => html`<tr><td><code>${k}</code></td><td><code>${v}</code></td></tr>`)}
          </tbody>
        </table>
      </div>
    </section>
  `;
}

function detailsBody(c: WatchedContainer, r: ContainersReport): SafeHtml {
  return html`
    <div class="detail-head">
      ${pill(containerLabel(c), containerTone(c))}
      <span class="muted">${c.status}</span>
      <span class="btn-row nowrap detail-actions">
        <button type="button" class="btn-ceramic" data-modal-commands="${c.name}">CLI &amp; Inspect</button>
        ${grafanaLink(c, r)}
      </span>
    </div>
    ${resourcesSection(c)}
    ${containerSection(c)}
    ${labelsSection(c)}
  `;
}

function openDetails(name: string): void {
  const r = report;
  const c = r?.containers.find((x) => x.name === name);
  if (!r || !c) return;
  const modal = openInfoModal({ title: c.name, description: 'Updates every 15 seconds while open.', body: detailsBody(c, r) });
  details = { name, modal };
  modal.closed.then(() => {
    if (details?.modal === modal) details = null;
  });
}

/** Keeps an open details modal in step with the latest report. */
function refreshDetails(r: ContainersReport): void {
  if (!details) return;
  const c = r.containers.find((x) => x.name === details!.name);
  details.modal.update(
    c ? detailsBody(c, r) : html`<p class="muted">This container is no longer running or no longer labelled kintsugi.watch=true.</p>`
  );
}

// ---------- page ----------

function render(): void {
  if (!report) return;
  const r = report;
  const connected = r.daemon.state === 'connected';

  setHtml(document.getElementById('docker-daemon-status')!, pill(daemonLabel(r), daemonTone(r.daemon)));
  const message = document.getElementById('docker-daemon-message')!;
  message.hidden = connected;
  message.textContent = connected ? '' : `Can't read containers from Docker (${r.daemon.state}): ${r.daemon.message}`;

  const tbody = document.getElementById('containers-detail-tbody')!;
  const env = getSelectedEnv();
  const shown = r.containers.filter((c) => matchesEnv(c, env));
  if (r.containers.length > 0 && shown.length === 0) {
    setHtml(
      tbody,
      html`<tr><td colspan="6" class="muted">No watched containers in ${environmentName(env)}. ${r.containers.length} in other environments: choose All Envs to see them.</td></tr>`
    );
  } else if (r.containers.length === 0) {
    setHtml(
      tbody,
      connected
        ? html`<tr><td colspan="6" class="muted">No containers labelled <code>kintsugi.watch=true</code> (${r.totalScanned} containers on this host).</td></tr>`
        : html`<tr><td colspan="6" class="muted">Container data unavailable.</td></tr>`
    );
  } else {
    setHtml(tbody, shown.map((c) => row(c, r)));
  }
  refreshDetails(r);
}

function bindEvents(): void {
  document.getElementById('containers-detail-tbody')!.addEventListener('click', (e) => {
    const btn = (e.target as Element).closest<HTMLElement>('[data-details]');
    if (btn?.dataset.details) openDetails(btn.dataset.details);
  });
  // The modal body is replaced on refresh, so listen on the dialog itself.
  document.getElementById('kintsugi-modal')!.addEventListener('click', (e) => {
    const btn = (e.target as Element).closest<HTMLElement>('[data-modal-commands]');
    const c = report?.containers.find((x) => x.name === btn?.dataset.modalCommands);
    if (!c) return;
    details?.modal.close(); // the drawer sits behind the modal
    openContainerCommands(c);
  });
}

/** `/containers?container=<name>` (Overview icons) opens that container's details once loaded. */
let pendingDetails = new URLSearchParams(location.search).get('container');

async function load(): Promise<void> {
  report = await fetchContainers();
  render();
  if (pendingDetails) {
    const name = pendingDetails;
    pendingDetails = null;
    // Drop the parameter so a reload after closing the modal doesn't reopen it.
    const url = new URL(location.href);
    url.searchParams.delete('container');
    history.replaceState(history.state, '', url);
    openDetails(name);
  }
}

bindEvents();
onViewChange(render);
load();
// Container state changes on its own; refresh while the page is visible.
setInterval(() => {
  if (document.visibilityState === 'visible') load();
}, REFRESH_MS);
