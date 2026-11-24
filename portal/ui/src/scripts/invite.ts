// portal/ui/src/scripts/invite.ts — accept an invitation or sign-in reset link:
// set a password + authenticator, or link an SSO account.
import { applyBrandName, fetchBranding } from '../lib/branding';
import { renderSSOButtons, type SSOInfo } from '../lib/sso';
import { bindThemeToggle } from '../lib/theme';

interface InviteInfo {
  email: string;
  role: string;
  purpose: 'enroll' | 'reset';
  expiresAt: string;
  totp: { secret: string; uri: string; qr: string };
  sso: SSOInfo;
}

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const errorEl = byId('invite-error');

function showError(message: string): void {
  errorEl.textContent = message;
  errorEl.hidden = false;
}

// The token is in the URL fragment so it never reaches server logs. Read it,
// then remove it from the address bar and browser history.
const token = new URLSearchParams(window.location.hash.slice(1)).get('token') ?? '';
history.replaceState(null, '', window.location.pathname);

async function start(): Promise<void> {
  if (!token) {
    byId('invite-loading').hidden = true;
    showError('This link is incomplete. Ask your administrator for a new one.');
    return;
  }
  const res = await fetch('/api/v1/invites/open', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
  });
  byId('invite-loading').hidden = true;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    showError(data.error ?? 'This link is not valid. Ask your administrator for a new one.');
    return;
  }
  render(data as InviteInfo);
}

function render(info: InviteInfo): void {
  byId('invite-heading').textContent = info.purpose === 'enroll' ? 'Set up your Kintsugi account' : 'Reset your sign-in';
  byId('invite-summary').textContent =
    `${info.email} · role: ${info.role} · link expires ${new Date(info.expiresAt).toLocaleString()}`;
  byId<HTMLImageElement>('totp-qr').src = info.totp.qr;
  byId('totp-secret').textContent = info.totp.secret;

  renderSSOButtons(info.sso, byId('sso-section'), byId('sso-buttons'), token);
  byId('invite-body').hidden = false;
}

byId<HTMLFormElement>('enroll-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  errorEl.hidden = true;
  const password = byId<HTMLInputElement>('new-password').value;
  if (password !== byId<HTMLInputElement>('confirm-password').value) {
    showError('The passwords do not match.');
    return;
  }
  const res = await fetch('/api/v1/invites/accept', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token, password, totp: byId<HTMLInputElement>('totp-code').value.trim() }),
  });
  if (res.ok) {
    window.location.href = '/';
    return;
  }
  const data = await res.json().catch(() => ({}));
  showError(data.error ?? `Setup failed (HTTP ${res.status})`);
});

bindThemeToggle(byId<HTMLButtonElement>('theme-toggle'));
start();

fetchBranding().then((b) => b && applyBrandName(b.name));
