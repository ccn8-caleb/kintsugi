// portal/ui/src/scripts/containers.ts — Platform Containers: watched workloads in
// a list, tile or network view (per-user choice), each opening the same Details modal.
import { formatBytes, getSelectedEnv, matchesEnv, onViewChange } from '../lib/api';
import { showCommandDrawer } from '../lib/drawer';
import { environmentName, envTag } from '../lib/environments';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openInfoModal, type InfoModal } from '../lib/modal';
import { containerLabel, containerTone, daemonTone, pill } from '../lib/status';
import {
  fetchWorkloads,
  formatWorkloadPorts,
  PRIVILEGE_LABEL,
  saveContainerView,
  type ContainerView,
  type Workload,
  type WorkloadsReport,
} from '../lib/workloads';
import { grafanaLink, muted, renderList } from './views/list';
import { renderNetwork, saveShowPeers, savedShowPeers } from './views/network';
import { renderTiles, saveGrouping, savedGrouping, type TileGrouping } from './views/tile';

const REFRESH_MS = 15_000;
const AVAILABLE_VIEWS: ContainerView[] = ['list', 'tile', 'network'];

let report: WorkloadsReport | null = null;
let view: ContainerView = 'list';
let grouping: TileGrouping = savedGrouping();
let showPeers = savedShowPeers();
/** The details modal, while open, so refreshes can update it. */
let details: { id: string; modal: InfoModal } | null = null;

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const pct = (ratio: number) => (ratio > 0 && ratio < 0.01 ? '<1%' : `${Math.round(ratio * 100)}%`);
const rate = (bytesPerSec: number) => `${formatBytes(bytesPerSec)}/s`;

function findWorkload(id: string): Workload | undefined {
  return report?.workloads.find((w) => w.id === id) ?? report?.peers.find((w) => w.id === id);
}

function openCommands(w: Workload): void {
  showCommandDrawer({
    title: `Container — ${w.name} (${w.id.replace(/^docker:/, '')})`,
    detail: `Image: ${w.image} · Ports: ${formatWorkloadPorts(w.ports)}`,
    command: w.commands.logs,
    modes: w.commands,
  });
}

// ---------- details modal ----------

function stat(label: string, value: SafeHtml | string, hint?: string): SafeHtml {
  return html`<div class="stat-item"><dt>${label}</dt><dd>${value}</dd>${hint ? html`<div class="muted meta">${hint}</div>` : ''}</div>`;
}

function kv(label: string, value: SafeHtml | string | undefined): SafeHtml {
  return value ? html`<dt>${label}</dt><dd>${value}</dd>` : html``;
}

function resourcesSection(w: Workload): SafeHtml {
  const s = w.resources;
  if (!s) {
    const why = !w.watched
      ? 'Only watched containers are sampled.'
      : w.state === 'running'
        ? 'The first sample arrives within 15 seconds.'
        : 'Only running containers are sampled.';
    return html`<section class="detail-section"><h4>Resources</h4><p class="muted">${why}</p></section>`;
  }
  const waiting = s.partial ? muted('next sample') : null;
  // Without a memory limit, Docker reports the host's memory as the limit, so say "available".
  const memoryHint = s.memoryLimitBytes > 0 ? `${pct(s.memoryBytes / s.memoryLimitBytes)} of ${formatBytes(s.memoryLimitBytes)} available` : undefined;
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
      <p class="muted meta">Sampled at ${new Date(s.sampledAt).toLocaleTimeString()}, every 15 seconds. Memory excludes reclaimable page cache, like <code>docker stats</code>.</p>
    </section>
  `;
}

function containerSection(w: Workload): SafeHtml {
  return html`
    <section class="detail-section">
      <h4>Container</h4>
      <dl class="kv">
        ${kv('ID', html`<code>${w.id.replace(/^docker:/, '')}</code>`)}
        ${kv('Image', html`<code>${w.image}</code>`)}
        ${kv('Compose project', w.group ? html`<code>${w.group}</code>` : undefined)}
        ${kv('Environment', w.environment ? envTag(w.environment) : html`<span class="muted">none (set a <code>kintsugi.env</code> label or map its Compose project in Settings)</span>`)}
        ${kv('Tier', w.tier)}
        ${kv('Created', w.createdAt ? new Date(w.createdAt).toLocaleString() : undefined)}
        ${kv('Health check', w.health ?? 'none')}
        ${kv('Exit code', w.exitCode !== undefined ? String(w.exitCode) : undefined)}
        ${kv('Ports', html`<span class="mono">${formatWorkloadPorts(w.ports)}</span>`)}
      </dl>
    </section>
  `;
}

function networkSection(w: Workload): SafeHtml {
  const routes = w.entrypoints.filter((e) => e.kind === 'route');
  return html`
    <section class="detail-section">
      <h4>Network &amp; access</h4>
      <dl class="kv">
        ${kv('Networks', w.networks.length ? html`${w.networks.map((n, i) => html`${i ? ', ' : ''}<code>${n}</code>`)}` : muted('none'))}
        ${kv('Routes', routes.length ? html`${routes.map((e) => html`<div><code>${e.label}</code> <span class="muted meta">${e.via ?? ''}${e.network ? ` via ${e.network}` : ''}</span></div>`)}` : undefined)}
        ${kv('Privileges', w.privileges.length ? html`${w.privileges.map((p) => html`<div><span class="privilege-badge">⚠ ${PRIVILEGE_LABEL[p.kind]}</span> <span class="muted meta">${p.detail}</span></div>`)}` : undefined)}
      </dl>
    </section>
  `;
}

function labelsSection(w: Workload): SafeHtml {
  // kintsugi.* labels first, then the rest (Compose, Traefik), each alphabetically.
  const labels = Object.entries(w.labels ?? {}).sort(([a], [b]) => {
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

function detailsBody(w: Workload, r: WorkloadsReport): SafeHtml {
  return html`
    ${w.watched ? '' : html`<p class="notice-info">Not watched: shown because it shares a network with a watched container. Add <code>kintsugi.watch=true</code> to sample it.</p>`}
    <div class="detail-head">
      ${pill(containerLabel(w), containerTone(w))}
      <span class="muted">${w.status}</span>
      <span class="btn-row nowrap detail-actions">
        <button type="button" class="btn-ceramic" data-modal-commands="${w.id}">CLI &amp; Inspect</button>
        ${w.watched ? grafanaLink(w, r) : ''}
      </span>
    </div>
    ${resourcesSection(w)}
    ${containerSection(w)}
    ${networkSection(w)}
    ${labelsSection(w)}
  `;
}

function openDetails(id: string): void {
  const r = report;
  const w = findWorkload(id);
  if (!r || !w) return;
  const modal = openInfoModal({ title: w.name, description: 'Updates every 15 seconds while open.', body: detailsBody(w, r) });
  details = { id, modal };
  modal.closed.then(() => {
    if (details?.modal === modal) details = null;
  });
}

/** Keeps an open details modal in step with the latest report. */
function refreshDetails(r: WorkloadsReport): void {
  if (!details) return;
  const w = findWorkload(details.id);
  details.modal.update(
    w ? detailsBody(w, r) : html`<p class="muted">This container is no longer running or no longer labelled kintsugi.watch=true.</p>`
  );
}

// ---------- page ----------

function showView(next: ContainerView): void {
  view = AVAILABLE_VIEWS.includes(next) ? next : 'list';
  document.querySelectorAll<HTMLButtonElement>('.view-switch [data-view]').forEach((b) => b.setAttribute('aria-checked', String(b.dataset.view === view)));
  document.querySelectorAll<HTMLElement>('[data-for-view]').forEach((el) => (el.hidden = el.dataset.forView !== view));
}

function render(): void {
  if (!report) return;
  const r = report;
  const source = r.sources[0];
  const connected = source?.state === 'connected';
  setHtml($('docker-daemon-status'), source ? pill(connected ? `${r.workloads.length} watched of ${source.totalScanned}` : `Docker ${source.state}`, daemonTone(source)) : '');
  const message = $('docker-daemon-message');
  message.hidden = connected;
  message.textContent = connected ? '' : `Can't read containers from Docker (${source?.state}): ${source?.message}`;

  const target = $('workload-view');
  const env = getSelectedEnv();
  const shown = r.workloads.filter((w) => matchesEnv(w, env));
  if (r.workloads.length === 0) {
    setHtml(
      target,
      connected
        ? html`<p class="muted view-empty">No containers labelled <code>kintsugi.watch=true</code> (${source.totalScanned} containers on this host).</p>`
        : html`<p class="muted view-empty">Container data unavailable.</p>`
    );
  } else if (shown.length === 0) {
    setHtml(target, html`<p class="muted view-empty">No watched containers in ${environmentName(env)}. ${r.workloads.length} in other environments: choose All Envs to see them.</p>`);
  } else if (view === 'tile') {
    renderTiles(target, shown, r, grouping);
  } else if (view === 'network') {
    renderNetwork(target, shown, r, showPeers);
  } else {
    renderList(target, shown, r);
  }
  refreshDetails(r);
}

function bindEvents(): void {
  $('workload-view').addEventListener('click', (e) => {
    const el = (e.target as Element).closest<HTMLElement | SVGElement>('[data-details]');
    if (el?.dataset.details) openDetails(el.dataset.details);
  });
  // Network map nodes are focusable <g role="button">: open them with Enter or Space too.
  $('workload-view').addEventListener('keydown', (e) => {
    const el = (e.target as Element).closest<SVGElement>('g[data-details]');
    if (!el?.dataset.details || (e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    openDetails(el.dataset.details);
  });
  // The modal body is replaced on refresh, so listen on the dialog itself.
  $('kintsugi-modal').addEventListener('click', (e) => {
    const btn = (e.target as Element).closest<HTMLElement>('[data-modal-commands]');
    const w = btn?.dataset.modalCommands ? findWorkload(btn.dataset.modalCommands) : undefined;
    if (!w) return;
    details?.modal.close(); // the drawer sits behind the modal
    openCommands(w);
  });
  document.querySelectorAll<HTMLButtonElement>('.view-switch [data-view]').forEach((btn) =>
    btn.addEventListener('click', () => {
      const next = btn.dataset.view as ContainerView;
      if (next === view) return;
      showView(next);
      render();
      saveContainerView(next);
    })
  );
  const peersBox = $<HTMLInputElement>('network-peers');
  peersBox.checked = showPeers;
  peersBox.addEventListener('change', () => {
    showPeers = peersBox.checked;
    saveShowPeers(showPeers);
    render();
  });
  const groupSelect = $<HTMLSelectElement>('tile-grouping');
  groupSelect.value = grouping;
  groupSelect.addEventListener('change', () => {
    grouping = groupSelect.value === 'tier' ? 'tier' : 'group';
    saveGrouping(grouping);
    render();
  });
}

/** `/containers?container=<name>` (Overview icons) opens that container's details once loaded. */
let pendingDetails = new URLSearchParams(location.search).get('container');
let firstLoad = true;

async function load(): Promise<void> {
  report = await fetchWorkloads();
  if (!report) return;
  if (firstLoad) {
    firstLoad = false;
    showView(report.view);
  }
  render();
  if (pendingDetails) {
    const w = report.workloads.find((x) => x.name === pendingDetails);
    pendingDetails = null;
    // Drop the parameter so a reload after closing the modal doesn't reopen it.
    const url = new URL(location.href);
    url.searchParams.delete('container');
    history.replaceState(history.state, '', url);
    if (w) openDetails(w.id);
  }
}

bindEvents();
onViewChange(render);
load();
// Container state changes on its own; refresh while the page is visible.
setInterval(() => {
  if (document.visibilityState === 'visible') load();
}, REFRESH_MS);
