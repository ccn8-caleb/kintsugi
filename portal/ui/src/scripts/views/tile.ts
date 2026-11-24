// Platform Containers → Tile view: cards grouped by Compose project or tier,
// with CPU and memory sparklines from the last 10 minutes of samples.
import { formatBytes } from '../../lib/api';
import { envTag } from '../../lib/environments';
import { html, setHtml, type SafeHtml } from '../../lib/html';
import { sparkline } from '../../lib/sparkline';
import { byContainerUrgency, containerLabel, containerTone, pill } from '../../lib/status';
import type { Workload, WorkloadsReport } from '../../lib/workloads';
import { muted, privilegeBadges } from './list';

export type TileGrouping = 'group' | 'tier';
const GROUPING_KEY = 'kintsugi_tile_grouping';

export const savedGrouping = (): TileGrouping => (localStorage.getItem(GROUPING_KEY) === 'tier' ? 'tier' : 'group');
export const saveGrouping = (g: TileGrouping): void => localStorage.setItem(GROUPING_KEY, g);

function metric(label: string, value: SafeHtml | string, chart: SafeHtml): SafeHtml {
  return html`<div class="tile-metric"><span class="tile-metric-label">${label}</span><span class="tile-metric-value">${value}</span>${chart}</div>`;
}

function card(w: Workload, minutes: number): SafeHtml {
  const r = w.resources;
  const history = r?.history ?? [];
  const cpu = r ? (r.partial ? muted('next sample') : `${r.cpuPercent.toFixed(1)}%`) : muted(w.state === 'running' ? 'collecting…' : '—');
  const mem = r ? formatBytes(r.memoryBytes) : muted('—');
  const routes = w.entrypoints.filter((e) => e.kind === 'route').map((e) => e.label);
  return html`
    <article class="workload-tile tone-${containerTone(w)}">
      <header class="workload-tile-head">
        <button type="button" class="link-button" data-details="${w.id}">${w.name}</button>
        ${pill(containerLabel(w), containerTone(w))}
      </header>
      <div class="muted meta wrap-cell"><code>${w.image}</code></div>
      ${w.environment ? html`<div class="meta">${envTag(w.environment)}</div>` : ''}
      <div class="tile-metrics">
        ${metric('CPU', cpu, sparkline(history.map((p) => p.cpuPercent), { minTop: 5 }, `CPU over the last ${minutes} minutes`))}
        ${metric('Memory', mem, sparkline(history.map((p) => p.memoryBytes), { minSpan: (r?.memoryBytes ?? 0) * 0.05 }, `Memory over the last ${minutes} minutes`))}
      </div>
      ${routes.length ? html`<div class="tile-routes">${routes.map((h) => html`<code>${h}</code>`)}</div>` : ''}
      ${w.privileges.length ? html`<div>${privilegeBadges(w)}</div>` : ''}
    </article>
  `;
}

export function renderTiles(target: HTMLElement, workloads: Workload[], r: WorkloadsReport, grouping: TileGrouping): void {
  const groups = new Map<string, Workload[]>();
  for (const w of workloads) {
    const key = grouping === 'tier' ? w.tier : w.group || 'No Compose project';
    groups.set(key, [...(groups.get(key) ?? []), w]);
  }
  // Groups with problems first, then alphabetical; within a group, problems first.
  const rank = (ws: Workload[]) => Math.min(...ws.map((w) => ({ fail: 0, warn: 1, neutral: 2, ok: 3 })[containerTone(w)]));
  const ordered = [...groups.entries()].sort(([a, wa], [b, wb]) => rank(wa) - rank(wb) || a.localeCompare(b));
  const minutes = Math.round((r.historyIntervalSeconds * 40) / 60);
  setHtml(
    target,
    ordered.map(
      ([name, ws]) => html`
        <section class="tile-group" aria-label="${name}">
          <h4 class="tile-group-head">${name} <span class="muted meta">${ws.length}</span></h4>
          <div class="workload-tiles">${byContainerUrgency(ws).map((w) => card(w, minutes))}</div>
        </section>
      `
    )
  );
}
