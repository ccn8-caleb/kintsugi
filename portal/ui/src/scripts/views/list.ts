// Platform Containers → List view: one row per watched workload.
import { formatBytes, grafanaContainerLink } from '../../lib/api';
import { envTag } from '../../lib/environments';
import { html, setHtml, type SafeHtml } from '../../lib/html';
import { containerLabel, containerTone, pill } from '../../lib/status';
import { PRIVILEGE_LABEL, type Workload, type WorkloadsReport } from '../../lib/workloads';

export const muted = (text: string) => html`<span class="muted">${text}</span>`;

export function grafanaLink(w: Workload, r: WorkloadsReport): SafeHtml {
  return html`<a class="btn-ceramic btn-subtle" data-grafana-container="${w.name}"
    href="${grafanaContainerLink(r.grafanaDashboardUrl, w.name)}" target="_blank" rel="noreferrer"
    title="CPU, memory, network and disk history in Grafana">Grafana&nbsp;↗</a>`;
}

/** Badges for host-level privileges (Docker socket, host network…). */
export function privilegeBadges(w: Workload): SafeHtml {
  return html`${w.privileges.map((p) => html`<span class="privilege-badge" title="${p.detail}">⚠ ${PRIVILEGE_LABEL[p.kind]}</span>`)}`;
}

/** cpuCell / memoryCell: the latest sample, or why there is none yet. */
export function cpuCell(w: Workload): SafeHtml {
  const s = w.resources;
  if (!s) return w.state === 'running' ? muted('collecting…') : muted('—');
  if (s.partial) return muted('next sample');
  return html`${s.cpuPercent.toFixed(1)}%`;
}

export function memoryCell(w: Workload): SafeHtml {
  const s = w.resources;
  if (!s) return w.state === 'running' ? muted('collecting…') : muted('—');
  return html`${formatBytes(s.memoryBytes)}`;
}

function row(w: Workload, r: WorkloadsReport): SafeHtml {
  const context = [w.group, w.tier].filter(Boolean).join(' · ');
  return html`
    <tr>
      <td>
        <button type="button" class="link-button" data-details="${w.id}" title="Show details">${w.name}</button>
        ${context || w.environment ? html`<div class="muted meta">${envTag(w.environment)}${w.environment && context ? ' · ' : ''}${context}</div>` : ''}
        ${w.privileges.length ? html`<div>${privilegeBadges(w)}</div>` : ''}
      </td>
      <td class="wrap-cell"><code>${w.image}</code></td>
      <td>
        ${pill(containerLabel(w), containerTone(w))}
        <div class="muted meta">${w.status}</div>
      </td>
      <td class="num">${cpuCell(w)}</td>
      <td class="num">${memoryCell(w)}</td>
      <td>
        <div class="btn-row nowrap">
          <button type="button" class="btn-ceramic" data-details="${w.id}">Details</button>
          ${grafanaLink(w, r)}
        </div>
      </td>
    </tr>
  `;
}

export function renderList(target: HTMLElement, workloads: Workload[], r: WorkloadsReport): void {
  setHtml(
    target,
    html`
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Container</th>
              <th>Image</th>
              <th>State</th>
              <th class="num">CPU</th>
              <th class="num">Memory</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody id="containers-detail-tbody">${workloads.map((w) => row(w, r))}</tbody>
        </table>
      </div>
    `
  );
}
