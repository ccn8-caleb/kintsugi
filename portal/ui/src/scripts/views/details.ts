// The container Details pop-up: live resources, container, network and labels.
// Shared by Platform Containers and the Overview, which opens it in place.
import { formatBytes } from '../../lib/api';
import { showCommandDrawer } from '../../lib/drawer';
import { envTag } from '../../lib/environments';
import { html, type SafeHtml } from '../../lib/html';
import { openInfoModal, type InfoModal } from '../../lib/modal';
import { containerLabel, containerTone, pill } from '../../lib/status';
import { formatWorkloadPorts, PRIVILEGE_LABEL, type Workload, type WorkloadsReport } from '../../lib/workloads';
import { grafanaLink, muted } from './list';

const pct = (ratio: number) => (ratio > 0 && ratio < 0.01 ? '<1%' : `${Math.round(ratio * 100)}%`);
const rate = (bytesPerSec: number) => `${formatBytes(bytesPerSec)}/s`;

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

export interface ContainerDetails {
  /** Opens the pop-up for a container in the current report. False if it isn't there. */
  open(id: string): boolean;
  /** Keeps an open pop-up in step with the latest report. */
  refresh(): void;
  isOpen(): boolean;
}

/** One per page. `report` returns the page's latest workloads report; `onClosed` runs when the user closes the pop-up. */
export function containerDetails(report: () => WorkloadsReport | null, onClosed?: () => void): ContainerDetails {
  let current: { id: string; modal: InfoModal } | null = null;
  const find = (id: string) => {
    const r = report();
    return r?.workloads.find((w) => w.id === id) ?? r?.peers.find((w) => w.id === id);
  };

  // The modal body is replaced on refresh, so listen on the dialog itself.
  document.getElementById('kintsugi-modal')!.addEventListener('click', (e) => {
    const btn = (e.target as Element).closest<HTMLElement>('[data-modal-commands]');
    const w = btn?.dataset.modalCommands ? find(btn.dataset.modalCommands) : undefined;
    if (!w) return;
    current?.modal.close(); // the drawer sits behind the modal
    openCommands(w);
  });

  return {
    open(id) {
      const r = report();
      const w = find(id);
      if (!r || !w) return false;
      const modal = openInfoModal({ title: w.name, description: 'Updates every 15 seconds while open.', body: detailsBody(w, r) });
      current = { id, modal };
      modal.closed.then(() => {
        if (current?.modal === modal) current = null;
        onClosed?.();
      });
      return true;
    },
    refresh() {
      const r = report();
      if (!current || !r) return;
      const w = find(current.id);
      current.modal.update(
        w ? detailsBody(w, r) : html`<p class="muted">This container is no longer running or no longer labelled kintsugi.watch=true.</p>`
      );
    },
    isOpen: () => current !== null,
  };
}
