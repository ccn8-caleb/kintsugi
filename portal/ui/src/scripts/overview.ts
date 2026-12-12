// portal/ui/src/scripts/overview.ts — the Control Tower summary page.
import {
  fetchAuditFindings,
  fetchAuditLog,
  fetchMe,
  fetchOpenPullRequests,
  fetchOverview,
  fetchPipelineRuns,
  getSelectedEnv,
  matchesEnv,
  onViewChange,
  type OverviewResponse,
} from '../lib/api';
import {
  auditLogBody,
  cardBody,
  containersBody,
  costBody,
  findingsBody,
  pipelineRunsBody,
  pullRequestsBody,
  scansBody,
} from '../lib/card-details';
import { fetchDashboard, fetchHostingCost, openDashboardSettings, renderSummary, type Dashboard } from '../lib/dashboard';
import { showCommandDrawer } from '../lib/drawer';
import { environmentName } from '../lib/environments';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openInfoModal, type InfoModal } from '../lib/modal';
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
import type { SummaryCard } from '../lib/summary-cards';
import { buildVscodeFileUri } from '../lib/vscode';
import { fetchWorkloads, type Workload, type WorkloadsReport } from '../lib/workloads';
import { createHud } from './hud';
import { containerDetails } from './views/details';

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

/** Overview icon: fill shows the state, the ring shows the healthcheck; opens the container's details (the link is for a new tab). */
function containerIcon(c: WatchedContainer) {
  const tone: Tone = containerTone(c);
  const stopped = c.state === 'exited' || c.state === 'dead';
  const label = `${c.name}: ${containerLabel(c)}`;
  return html`
    <a
      class="container-icon tone-${tone} health-${c.health ?? 'none'}${stopped ? ' is-stopped' : ''}"
      href="/containers?container=${encodeURIComponent(c.name)}"
      data-container-name="${c.name}"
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

/** HUD mode is always tiles: its alert bar does the job of Grouped's attention list. */
function drawSummary(): void {
  if (!dashboard) return;
  const view = hud.active && dashboard.view === 'grouped' ? 'meters' : dashboard.view;
  renderSummary(byId('summary-cards'), { ...dashboard, view });
}

const hud = createHud(loadSummary, drawSummary);

async function loadSummary(): Promise<void> {
  const r = await fetchDashboard().catch(() => ({ ok: false as const, error: 'the portal did not answer' }));
  if (!r.ok && hud.active) return hud.failed(r.error ?? 'unknown error');
  if (!('data' in r) || !r.ok) {
    setHtml(byId('summary-cards'), html`<p class="form-error summary-empty">Could not load the summary: ${r.error ?? 'unknown error'}</p>`);
    return;
  }
  const before = dashboard?.cards ?? [];
  dashboard = r.data;
  drawSummary();
  hud.refreshed(before, dashboard.cards);
}

byId('customize-summary-btn').addEventListener('click', async () => {
  if (!dashboard) return;
  const updated = await openDashboardSettings(dashboard, await fetchMe());
  if (updated) {
    dashboard = updated;
    drawSummary();
  }
});

// ---- Details over the page: what's behind a card, and one container ----

let workloads: WorkloadsReport | null = null;
/** The id of what opened the pop-up. A refresh may have replaced the element since. */
let opener = '';

/** The browser returns focus by itself unless the opener was redrawn meanwhile. */
function restoreFocus(): void {
  if (document.activeElement === document.body) document.getElementById(opener)?.focus();
}

const container = containerDetails(() => workloads, restoreFocus);

/** Opens the pop-up at once, then fills it. `fill` gets the modal and whether the user has closed it. */
function openWhileLoading(title: string, description: string, first: SafeHtml, fill: (modal: InfoModal, closed: () => boolean) => Promise<void>): void {
  const modal = openInfoModal({ title, description, body: first });
  let closed = false;
  modal.closed.then(() => {
    closed = true;
    restoreFocus();
  });
  fill(modal, () => closed).catch((err: Error) => modal.update(html`${first}<p class="form-error">Could not load the details: ${err.message}</p>`));
}

async function loadWorkloads(): Promise<Workload[]> {
  workloads = await fetchWorkloads();
  return workloads?.workloads ?? [];
}

function openContainer(name: string): void {
  openWhileLoading(name, 'Container details', html`<p class="muted">Loading…</p>`, async (modal, closed) => {
    const w = (await loadWorkloads()).find((x) => x.name === name);
    if (closed()) return;
    if (!w) return modal.update(html`<p class="muted">This container is no longer running or no longer labelled kintsugi.watch=true.</p>`);
    modal.close();
    container.open(w.id);
  });
}

/** The items behind a card, or undefined when the figure is all there is. */
async function behindCard(c: SummaryCard): Promise<SafeHtml | undefined> {
  switch (c.id) {
    case 'containers':
      return containersBody(await loadWorkloads(), 'state');
    case 'host_memory':
    case 'container_memory':
      return containersBody(await loadWorkloads(), 'memory');
    case 'host_load':
    case 'container_cpu':
    case 'container_network':
    case 'container_disk_io':
      return containersBody(await loadWorkloads(), 'cpu');
    case 'policy_violations':
    case 'compliance': {
      const data = await fetchAuditFindings();
      return data ? findingsBody(data) : undefined;
    }
    case 'last_scan':
      return scansBody((await fetchAuditFindings())?.runs ?? []);
    case 'pipelines':
      return pipelineRunsBody((await fetchPipelineRuns({}))?.runs ?? [], Number(c.value) || 0);
    case 'pull_requests':
      return pullRequestsBody((await fetchOpenPullRequests())?.pullRequests ?? []);
    case 'audit_events':
    case 'sign_ins': {
      const page = await fetchAuditLog('all');
      return page ? auditLogBody(page.entries, Number(c.value) || 0, c.id === 'sign_ins', page.next !== null) : undefined;
    }
    case 'monthly_cost': {
      const r = await fetchHostingCost();
      if (!r.ok) throw new Error(r.error ?? 'unknown error');
      return r.data.configured ? costBody(r.data.cost, r.data.energyKwh) : undefined;
    }
  }
  return undefined;
}

function openCard(id: string): void {
  const c = dashboard?.cards.find((x) => x.id === id);
  if (!c) return;
  // These name the one container that matters, so go straight to it.
  if (id.startsWith('container_') && c.subject) return openContainer(c.subject.name);
  const about = dashboard?.catalog.find((x) => x.id === id)?.description ?? '';
  openWhileLoading(c.title, about, cardBody(c, undefined), async (modal) => {
    const [behind, me] = await Promise.all([behindCard(c), fetchMe()]);
    modal.update(cardBody(c, me?.role, behind));
  });
}

byId('hud').addEventListener('click', (e) => {
  const el = (e.target as Element).closest<HTMLElement>('[data-open-card]');
  if (!el?.dataset.openCard) return;
  opener = el.id;
  openCard(el.dataset.openCard);
});
byId('watched-containers-grid').addEventListener('click', (e) => {
  const icon = (e.target as Element).closest<HTMLElement>('[data-container-name]');
  // Ctrl, ⌘ and Shift still open the Containers page in a tab or window.
  if (!icon?.dataset.containerName || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  opener = '';
  openContainer(icon.dataset.containerName);
});
// A card's list of containers: each name opens that container instead.
byId('kintsugi-modal').addEventListener('click', (e) => {
  const name = (e.target as Element).closest<HTMLElement>('[data-open-container]')?.dataset.openContainer;
  if (!name) return;
  byId('modal-cancel-x').click();
  container.open(name);
});
setInterval(() => {
  if (container.isOpen() && document.visibilityState === 'visible') loadWorkloads().then(() => container.refresh(), () => {});
}, 15_000);

onViewChange(render);
loadSummary();
fetchOverview().then((data) => {
  state = data;
  render();
});
// Keep the numbers current while the page is open.
setInterval(() => {
  // HUD mode refreshes by itself, more often.
  if (document.visibilityState === 'visible' && !hud.active) loadSummary();
}, 60_000);
