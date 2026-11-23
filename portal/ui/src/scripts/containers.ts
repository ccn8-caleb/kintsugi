// portal/ui/src/scripts/containers.ts
import {
  bindSharedShellEvents,
  fetchOverview,
  formatPorts,
  showCommandDrawer,
  type OverviewResponse,
} from '../lib/api';
import { html, joinHtml, setHtml } from '../lib/html';

let state: OverviewResponse | null = null;

function render(): void {
  if (!state) return;
  const containers = state.dockerWatch?.containers ?? [];
  document.getElementById('docker-daemon-status')!.textContent =
    state.dockerWatch?.daemonStatus ?? `${containers.length} watched`;

  const tbody = document.getElementById('containers-detail-tbody')!;
  if (containers.length === 0) {
    setHtml(
      tbody,
      html`<tr><td colspan="7" class="muted">No containers with <code>kintsugi.watch=true</code> detected.</td></tr>`
    );
    return;
  }

  setHtml(
    tbody,
    containers.map((c) => {
      const pillClass = c.state === 'running' ? 'pill-ok' : 'pill-sleep';
      const labelEntries = Object.entries(c.labels ?? {});
      const labelsHtml =
        labelEntries.length > 0
          ? joinHtml(labelEntries.map(([k, v]) => html`<code>${k}=${v}</code>`), ' ')
          : html`<span class="muted">—</span>`;
      return html`
        <tr>
          <td>
            <strong>${c.name}</strong>
            <div class="muted" style="font-size: 0.72rem;">ID: <code>${c.id}</code></div>
          </td>
          <td>${c.tier}</td>
          <td><code>${c.image}</code></td>
          <td class="mono" style="font-size: 0.78rem;">${formatPorts(c.ports)}</td>
          <td style="font-size: 0.75rem;">${labelsHtml}</td>
          <td>
            <span class="pill ${pillClass}">${c.state}</span>
            <div class="muted" style="font-size: 0.72rem;">${c.status}</div>
          </td>
          <td>
            <button type="button" class="btn-ceramic" data-inspect-container="${c.name}">
              CLI &amp; Inspect
            </button>
          </td>
        </tr>
      `;
    })
  );

  tbody.querySelectorAll<HTMLButtonElement>('button[data-inspect-container]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const item = containers.find((x) => x.name === btn.dataset.inspectContainer);
      if (!item) return;

      const cmds = {
        logs: item.logsCommand,
        stats: item.statsCommand ?? `docker stats --no-stream ${item.name}`,
        inspect: item.inspectCommand ?? `docker inspect ${item.name}`,
      };

      const modeBar = document.getElementById('container-cmd-modes');
      if (modeBar) {
        modeBar.style.display = 'flex';
        modeBar.querySelectorAll<HTMLButtonElement>('button[data-cmd-mode]').forEach((modeBtn) => {
          const mode = modeBtn.dataset.cmdMode as 'logs' | 'stats' | 'inspect' | undefined;
          if (!mode) return;
          modeBtn.classList.toggle('btn-subtle', mode !== 'logs');
          modeBtn.onclick = () => {
            modeBar.querySelectorAll<HTMLButtonElement>('button[data-cmd-mode]').forEach((b) => {
              b.classList.toggle('btn-subtle', b !== modeBtn);
            });
            showCommandDrawer(
              `Container — ${item.name} (${item.id})`,
              `Image: ${item.image} · Ports: ${formatPorts(item.ports)}`,
              cmds[mode],
              true
            );
          };
        });
      }

      showCommandDrawer(
        `Container — ${item.name} (${item.id})`,
        `Image: ${item.image} · Ports: ${formatPorts(item.ports)}`,
        cmds.logs,
        true
      );
    });
  });
}

bindSharedShellEvents(() => state, render);
fetchOverview().then((data) => {
  state = data;
  render();
});
