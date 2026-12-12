// portal/ui/src/scripts/containers.ts — Platform Containers: watched workloads in
// a list, tile or network view (per-user choice), each opening the same Details modal.
import { getSelectedEnv, matchesEnv, onViewChange } from '../lib/api';
import { environmentName } from '../lib/environments';
import { html, setHtml } from '../lib/html';
import { daemonTone, pill } from '../lib/status';
import {
  fetchWorkloads,
  saveContainerView,
  type ContainerView,
  type WorkloadsReport,
} from '../lib/workloads';
import { containerDetails } from './views/details';
import { renderList } from './views/list';
import { renderNetwork, saveShowPeers, savedShowPeers } from './views/network';
import { renderTiles, saveGrouping, savedGrouping, type TileGrouping } from './views/tile';

const REFRESH_MS = 15_000;
const AVAILABLE_VIEWS: ContainerView[] = ['list', 'tile', 'network'];

let report: WorkloadsReport | null = null;
let view: ContainerView = 'list';
let grouping: TileGrouping = savedGrouping();
let showPeers = savedShowPeers();
const details = containerDetails(() => report);

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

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
  details.refresh();
}

function bindEvents(): void {
  $('workload-view').addEventListener('click', (e) => {
    const el = (e.target as Element).closest<HTMLElement | SVGElement>('[data-details]');
    if (el?.dataset.details) details.open(el.dataset.details);
  });
  // Network map nodes are focusable <g role="button">: open them with Enter or Space too.
  $('workload-view').addEventListener('keydown', (e) => {
    const el = (e.target as Element).closest<SVGElement>('g[data-details]');
    if (!el?.dataset.details || (e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    details.open(el.dataset.details);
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
    if (w) details.open(w.id);
  }
}

bindEvents();
onViewChange(render);
load();
// Container state changes on its own; refresh while the page is visible.
setInterval(() => {
  if (document.visibilityState === 'visible') load();
}, REFRESH_MS);
