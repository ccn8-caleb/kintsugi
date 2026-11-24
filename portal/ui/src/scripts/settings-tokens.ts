// Settings → Access tokens: the signed-in user's personal access tokens.
import { html, setHtml } from '../lib/html';
import { openConfirmModal, openLinkModal } from '../lib/modal';
import { pill } from '../lib/status';

interface Token {
  id: string;
  name: string;
  prefix: string;
  createdAt: string;
  expiresAt: string;
  lastUsedAt?: string;
  revokedAt?: string;
}

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString() : '—');

function showError(message: string | null): void {
  const el = $('token-error');
  el.hidden = !message;
  el.textContent = message ?? '';
}

async function load(): Promise<void> {
  const res = await fetch('/api/v1/me/tokens');
  if (!res.ok) {
    setHtml($('token-tbody'), html`<tr><td colspan="7" class="form-error">Could not load your tokens (HTTP ${res.status}).</td></tr>`);
    return;
  }
  const { tokens } = (await res.json()) as { tokens: Token[] };
  const now = Date.now();
  setHtml(
    $('token-tbody'),
    tokens.length === 0
      ? html`<tr><td colspan="7" class="muted">No tokens yet.</td></tr>`
      : tokens.map((t) => {
          const expired = new Date(t.expiresAt).getTime() <= now;
          const status = t.revokedAt ? pill('revoked', 'neutral') : expired ? pill('expired', 'neutral') : pill('active', 'ok');
          return html`
            <tr>
              <td><strong>${t.name}</strong></td>
              <td><code>${t.prefix}…</code></td>
              <td class="muted">${day(t.createdAt)}</td>
              <td class="muted">${day(t.expiresAt)}</td>
              <td class="muted">${t.lastUsedAt ? new Date(t.lastUsedAt).toLocaleString() : 'never'}</td>
              <td>${status}</td>
              <td>${!t.revokedAt && !expired ? html`<button type="button" class="btn-ceramic btn-subtle btn-danger" data-revoke="${t.id}" data-name="${t.name}">Revoke</button>` : ''}</td>
            </tr>
          `;
        })
  );
}

export function initTokensTab(): void {
  $('token-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    showError(null);
    const name = $<HTMLInputElement>('token-name');
    const res = await fetch('/api/v1/me/tokens', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: name.value, expiresInDays: Number($<HTMLSelectElement>('token-days').value) }),
    });
    const body = (await res.json().catch(() => ({}))) as { secret?: string; error?: string };
    if (!res.ok || !body.secret) return showError(body.error ?? `Could not create the token (HTTP ${res.status}).`);
    name.value = '';
    await load();
    await openLinkModal({
      title: 'Your new access token',
      description: 'Copy it now: it is shown only this once. Paste it into the Kintsugi VSCode extension (Kintsugi: Sign in).',
      link: body.secret,
    });
  });
  $('token-tbody').addEventListener('click', async (e) => {
    const btn = (e.target as Element).closest<HTMLElement>('[data-revoke]');
    if (!btn) return;
    const ok = await openConfirmModal({
      title: `Revoke “${btn.dataset.name}”?`,
      description: 'Anything using this token stops working immediately.',
      confirmLabel: 'Revoke token',
      requireCode: false,
      danger: true,
    });
    if (ok === null) return;
    const res = await fetch(`/api/v1/me/tokens/${btn.dataset.revoke}`, { method: 'DELETE' });
    if (!res.ok) showError(`Could not revoke the token (HTTP ${res.status}).`);
    await load();
  });
  load();
}
