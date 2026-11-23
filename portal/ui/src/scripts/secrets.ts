// portal/ui/src/scripts/secrets.ts — configuration values and write-only secret rotation.
import { fetchOverview, getSelectedEnv, matchesEnv, onViewChange, type OverviewResponse } from '../lib/api';
import { html, setHtml } from '../lib/html';
import { openSecretRotateModal } from '../lib/modal';
import { pill } from '../lib/status';

let state: OverviewResponse | null = null;

async function reload(refresh = false): Promise<void> {
  state = await fetchOverview(refresh);
  render();
}

async function rotate(key: string, vaultPath: string): Promise<void> {
  const value = await openSecretRotateModal(key, vaultPath);
  if (!value) return;
  const res = await fetch('/api/v1/secrets/rotate', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ key, value }),
  });
  // The server says what actually happened (e.g. recorded but not stored).
  const body = await res.json().catch(() => ({}));
  const status = document.getElementById('rotate-status')!;
  status.textContent = body.message ?? body.error ?? `Rotation failed (HTTP ${res.status})`;
  status.hidden = false;
  if (res.ok) await reload(true);
}

function render(): void {
  if (!state) return;
  const data = state;
  const env = getSelectedEnv();

  setHtml(
    document.getElementById('configs-tbody')!,
    data.configs
      .filter((cfg) => matchesEnv(cfg, env))
      .map((cfg) => html`<tr><td><code>${cfg.key}</code></td><td>${cfg.environment}</td><td>${cfg.value}</td></tr>`)
  );

  const secretsTbody = document.getElementById('secrets-tbody')!;
  setHtml(
    secretsTbody,
    data.secrets.map(
      (sec) => html`
        <tr>
          <td><code>${sec.key}</code></td>
          <td class="muted">${sec.vaultPath}</td>
          <td>${pill(sec.esoStatus, 'ok')}</td>
          <td><button type="button" class="btn-ceramic" data-rotate="${sec.key}">Rotate</button></td>
        </tr>
      `
    )
  );
  secretsTbody.querySelectorAll<HTMLButtonElement>('button[data-rotate]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const sec = data.secrets.find((s) => s.key === btn.dataset.rotate);
      if (sec) rotate(sec.key, sec.vaultPath);
    });
  });
}

onViewChange(render);
reload();
