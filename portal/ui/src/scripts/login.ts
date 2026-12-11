// portal/ui/src/scripts/login.ts — password + TOTP sign-in, SSO buttons and SSO error messages.
import { renderSSOButtons, type SSOInfo } from '../lib/sso';
import { applyBrandName, type Branding } from '../lib/branding';
import { bindThemeToggle } from '../lib/theme';

interface AuthConfig {
  twoFaEnforced: boolean;
  devMode: boolean;
  sso: SSOInfo;
  branding?: Branding;
}

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

// Failed SSO sign-ins return here as ?sso_error=<code>; details are in the server log.
const SSO_ERRORS: Record<string, string> = {
  not_linked: 'Your SSO account is not linked to a Kintsugi user. Ask an administrator for an invitation.',
  mfa_required: 'Your identity provider did not confirm multi-factor authentication. Sign in with MFA and try again.',
  invite_invalid: 'That invitation link is invalid, expired or already used. Ask an administrator for a new one.',
  invite_email_mismatch: 'The SSO account you used does not match the email on the invitation.',
  invite_email_missing: 'Your identity provider did not send an email address, so the invitation could not be checked. Ask an administrator.',
  identity_taken: 'That SSO account is already linked to a different Kintsugi user.',
  provider_error: 'The identity provider reported an error or the sign-in was cancelled.',
  state_mismatch: 'The sign-in could not be verified. Please start again from this page.',
  expired: 'The sign-in took too long or was already used. Please try again.',
  rate_limited: 'Too many attempts. Please wait a few minutes and try again.',
};

function showError(el: HTMLElement, message: string): void {
  el.textContent = message;
  el.hidden = false;
}

function showSSOErrorFromURL(): void {
  const code = new URLSearchParams(window.location.search).get('sso_error');
  if (!code) return;
  showError(byId('sso-error'), SSO_ERRORS[code] ?? 'Single sign-on failed. Please try again.');
  history.replaceState(null, '', window.location.pathname);
}

function applyAuthConfig(cfg: AuthConfig): void {
  if (cfg.branding) {
    applyBrandName(cfg.branding.name);
    const message = document.getElementById('login-message');
    if (message) {
      message.textContent = cfg.branding.loginMessage;
      message.hidden = !cfg.branding.loginMessage;
    }
  }
  const badge = document.getElementById('twofa-status-badge');
  if (badge) {
    badge.textContent = cfg.twoFaEnforced ? '2FA Enforced' : '2FA Off (Dev Bypass)';
    badge.classList.toggle('badge-2fa-off', !cfg.twoFaEnforced);
  }
  renderSSOButtons(cfg.sso, byId('sso-section'), byId('sso-buttons'));

  // Dev mode only: pre-fill the well-known local admin and show the TOTP seed hint.
  if (cfg.devMode) {
    const email = byId<HTMLInputElement>('email');
    const password = byId<HTMLInputElement>('password');
    if (!email.value) email.value = 'admin@kintsugi.local';
    if (!password.value) password.value = 'kintsugi-dev';
    byId('dev-mode-hint').hidden = false;
  }
}

byId<HTMLFormElement>('login-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const errorEl = byId('login-error');
  errorEl.hidden = true;

  const res = await fetch('/api/v1/auth/login', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      email: byId<HTMLInputElement>('email').value,
      password: byId<HTMLInputElement>('password').value,
      totp: byId<HTMLInputElement>('totp').value,
    }),
  });
  if (res.ok) {
    window.location.href = '/';
    return;
  }
  const data = await res.json().catch(() => ({}));
  showError(errorEl, data.error || 'Invalid credentials or 2FA code');
});

bindThemeToggle(byId<HTMLButtonElement>('theme-toggle'));
showSSOErrorFromURL();
fetch('/api/v1/auth/config')
  .then((r) => (r.ok ? (r.json() as Promise<AuthConfig>) : null))
  .then((cfg) => cfg && applyAuthConfig(cfg))
  .catch(() => {
    // Keep the defaults (2FA badge on, no SSO buttons) if the config can't be loaded.
  });
