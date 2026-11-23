// portal/ui/src/scripts/secrets.ts
import {
  bindSharedShellEvents,
  fetchOverview,
  getSelectedEnv,
  type OverviewResponse,
} from '../lib/api';
import { html, setHtml } from '../lib/html';
import { openSecretRotateModal } from '../lib/modal';

let state: OverviewResponse | null = null;

async function reload(): Promise<void> {
  state = await fetchOverview();
  render();
}

function render(): void {
  if (!state) return;
  const current = state;
  const envFilter = getSelectedEnv();

  const configsTbody = document.getElementById('configs-tbody')!;
  setHtml(
    configsTbody,
    current.configs
      .filter((cfg) => envFilter === 'all' || cfg.environment === envFilter)
      .map((cfg) => html`<tr><td><code>${cfg.key}</code></td><td>${cfg.environment}</td><td>${cfg.value}</td></tr>`)
  );

  const secretsTbody = document.getElementById('secrets-tbody')!;
  setHtml(
    secretsTbody,
    current.secrets.map(
      (sec) => html`
        <tr>
          <td><code>${sec.key}</code></td>
          <td class="muted">${sec.vaultPath}</td>
          <td><span class="pill pill-ok">${sec.esoStatus}</span></td>
          <td><button type="button" class="btn-ceramic" data-rotate="${sec.key}">Rotate</button></td>
        </tr>
      `
    )
  );

  secretsTbody.querySelectorAll<HTMLButtonElement>('button[data-rotate]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const key = btn.dataset.rotate;
      if (!key) return;
      const secMeta = current.secrets.find((s) => s.key === key);
      const newValue = await openSecretRotateModal(key, secMeta?.vaultPath ?? 'vault');
      if (!newValue) return;

      const res = await fetch('/api/v1/secrets/rotate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key, value: newValue }),
      });
      if (res.ok) {
        await reload();
      }
    });
  });
}

bindSharedShellEvents(() => state, render);
reload();
