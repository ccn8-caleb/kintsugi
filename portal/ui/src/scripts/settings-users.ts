// Settings → Users & Access: user administration (admins only; enforced server-side).
import { fetchMe, type Operator } from '../lib/api';
import { html, setHtml } from '../lib/html';
import { openConfirmModal, openLinkModal } from '../lib/modal';

type Role = 'viewer' | 'operator' | 'admin';

interface AdminUser {
  id: string;
  email: string;
  role: Role;
  disabled: boolean;
  hasPassword: boolean;
  totpEnabled: boolean;
  providers: string[];
  lastLoginAt: string | null;
  createdAt: string;
}

interface PendingInvite {
  id: string;
  purpose: 'enroll' | 'reset';
  email: string;
  role: Role;
  createdBy: string;
  expiresAt: string;
}

interface UsersResponse {
  users: AdminUser[];
  invites: PendingInvite[];
  currentUser: string;
  /** auth_identities provider key → display name, e.g. "oidc:https://…" → "Microsoft 365" */
  providerNames: Record<string, string>;
}

const ROLES: Role[] = ['viewer', 'operator', 'admin'];

let me: Operator | null = null;
let data: UsersResponse | null = null;

/** Each card has its own error line, so a message shows next to the action that failed. */
type ErrorSpot = 'invite' | 'users' | 'links';
const ERROR_IDS: Record<ErrorSpot, string> = { invite: 'admin-error', users: 'users-error', links: 'links-error' };

/** Clears every card's error, then shows message (if any) in the given card. */
function showError(spot: ErrorSpot, message: string | null): void {
  for (const [key, id] of Object.entries(ERROR_IDS)) {
    const el = document.getElementById(id) as HTMLParagraphElement | null;
    if (!el) continue;
    const text = key === spot ? message : null;
    el.hidden = !text;
    el.textContent = text ?? '';
  }
}

/**
 * The server wants a recent sign-in (SSO accounts without an authenticator must
 * have signed in within the last 10 minutes). Explains why and offers to sign
 * out, so the admin can sign in again and repeat the change.
 */
async function askToSignInAgain(): Promise<void> {
  const again = await openConfirmModal({
    title: 'Sign in again to continue',
    description:
      'You signed in more than 10 minutes ago, so this change was not made. ' +
      'For your security, sign in again with your identity provider, then repeat the change.',
    confirmLabel: 'Sign In Again',
    requireCode: false,
  });
  if (again === null) return;
  await fetch('/api/v1/auth/logout', { method: 'POST' });
  window.location.href = '/login';
}

async function load(): Promise<void> {
  const res = await fetch('/api/v1/admin/users');
  if (res.status === 401) {
    window.location.href = '/login';
    return;
  }
  if (res.status === 403) return; // the tab is hidden for non-admins
  data = (await res.json()) as UsersResponse;
  render();
}

/**
 * Runs a sensitive admin request: asks for confirmation (with an authenticator
 * code when the admin has one), sends it, and reports errors. Returns the
 * parsed JSON body on success, or null if cancelled/failed.
 */
async function confirmAndSend(
  spot: ErrorSpot,
  confirm: { title: string; description: string; confirmLabel: string; danger?: boolean },
  method: string,
  url: string,
  body: Record<string, unknown> = {}
): Promise<Record<string, unknown> | null> {
  const hasTotp = me?.hasTotp ?? true;
  const code = await openConfirmModal({ ...confirm, requireCode: hasTotp });
  if (code === null) return null;

  showError(spot, null);
  const res = await fetch(url, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...body, confirmCode: code }),
  });
  const json = (await res.json().catch(() => ({}))) as Record<string, unknown>;
  if (!res.ok) {
    if (json.code === 'reauth_required') {
      await askToSignInAgain();
    } else {
      showError(spot, typeof json.error === 'string' ? json.error : `Request failed (HTTP ${res.status})`);
    }
    return null;
  }
  return json;
}

function signInMethods(u: AdminUser, names: Record<string, string>): string {
  // Unknown keys are providers removed from config since the user linked them.
  const methods = u.providers.map((p) => names[p] ?? `SSO (no longer configured: ${p.replace(/^oidc:/, '')})`);
  return methods.length > 0 ? methods.join(', ') : 'Not set up';
}

function formatDate(value: string | null): string {
  return value ? new Date(value).toLocaleString() : '—';
}

function render(): void {
  if (!data) return;
  const current = data;

  setHtml(
    document.getElementById('users-tbody')!,
    current.users.map((u) => {
      const isSelf = u.id === current.currentUser;
      const roleOptions = ROLES.map(
        (r) => html`<option value="${r}" ${r === u.role ? html`selected` : ''}>${r}</option>`
      );
      return html`
        <tr>
          <td>
            <strong>${u.email}</strong>
            ${isSelf ? html`<span class="muted">(you)</span>` : ''}
          </td>
          <td>
            <select data-role-for="${u.id}" ${isSelf ? html`disabled title="You cannot change your own role"` : ''}>
              ${roleOptions}
            </select>
          </td>
          <td class="muted">${signInMethods(u, current.providerNames)}</td>
          <td>
            <span class="pill ${u.disabled ? 'pill-fail' : 'pill-ok'}">${u.disabled ? 'Disabled' : 'Active'}</span>
          </td>
          <td class="muted">${formatDate(u.lastLoginAt)}</td>
          <td>
            ${isSelf
              ? html`<span class="muted">—</span>`
              : html`
                <div class="btn-row">
                  <button type="button" class="btn-ceramic btn-subtle" data-toggle="${u.id}">
                    ${u.disabled ? 'Enable' : 'Disable'}
                  </button>
                  <button type="button" class="btn-ceramic btn-subtle" data-reset="${u.id}">Reset Sign-in</button>
                  <button type="button" class="btn-ceramic btn-subtle btn-danger" data-delete="${u.id}">Delete</button>
                </div>
              `}
          </td>
        </tr>
      `;
    })
  );

  setHtml(
    document.getElementById('invites-tbody')!,
    current.invites.length === 0
      ? html`<tr><td colspan="6" class="muted">No pending links.</td></tr>`
      : current.invites.map(
          (inv) => html`
            <tr>
              <td>${inv.email}</td>
              <td>${inv.purpose === 'enroll' ? 'Invitation' : 'Sign-in reset'}</td>
              <td>${inv.role}</td>
              <td class="muted">${inv.createdBy}</td>
              <td class="muted">${formatDate(inv.expiresAt)}</td>
              <td><button type="button" class="btn-ceramic btn-subtle" data-revoke="${inv.id}">Revoke</button></td>
            </tr>
          `
        )
  );

  bindRowActions(current);
}

function bindRowActions(current: UsersResponse): void {
  const userById = (id: string | undefined) => current.users.find((u) => u.id === id);

  document.querySelectorAll<HTMLSelectElement>('select[data-role-for]').forEach((select) => {
    select.addEventListener('change', async () => {
      const user = userById(select.dataset.roleFor);
      if (!user) return;
      const next = select.value as Role;
      const ok = await confirmAndSend(
        'users',
        {
          title: `Change role — ${user.email}`,
          description: `Change role from ${user.role} to ${next}. This takes effect on their next request.`,
          confirmLabel: 'Change Role',
        },
        'PATCH',
        `/api/v1/admin/users/${encodeURIComponent(user.id)}`,
        { role: next }
      );
      if (ok) await load();
      else select.value = user.role;
    });
  });

  document.querySelectorAll<HTMLButtonElement>('button[data-toggle]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const user = userById(btn.dataset.toggle);
      if (!user) return;
      const disabling = !user.disabled;
      const ok = await confirmAndSend(
        'users',
        {
          title: `${disabling ? 'Disable' : 'Enable'} — ${user.email}`,
          description: disabling
            ? 'They will be signed out everywhere and cannot sign in until re-enabled.'
            : 'They will be able to sign in again with their existing credentials.',
          confirmLabel: disabling ? 'Disable User' : 'Enable User',
        },
        'PATCH',
        `/api/v1/admin/users/${encodeURIComponent(user.id)}`,
        { disabled: disabling }
      );
      if (ok) await load();
    });
  });

  document.querySelectorAll<HTMLButtonElement>('button[data-reset]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const user = userById(btn.dataset.reset);
      if (!user) return;
      const result = await confirmAndSend(
        'users',
        {
          title: `Reset sign-in — ${user.email}`,
          description:
            'Removes their password and authenticator and signs them out everywhere. ' +
            'You will get a one-time link for them to set new ones, or to link another SSO provider ' +
            '(e.g. when moving from Authentik to Microsoft 365). Existing SSO sign-ins keep working.',
          confirmLabel: 'Reset Sign-in',
        },
        'POST',
        `/api/v1/admin/users/${encodeURIComponent(user.id)}/reset`
      );
      if (!result) return;
      await openLinkModal({
        title: 'Sign-in reset link',
        description: `Send this to ${user.email} over a trusted channel. It works once and expires in 24 hours.`,
        link: String(result.link),
      });
      await load();
    });
  });

  document.querySelectorAll<HTMLButtonElement>('button[data-delete]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const user = userById(btn.dataset.delete);
      if (!user) return;
      const ok = await confirmAndSend(
        'users',
        {
          title: `Delete — ${user.email}`,
          description:
            'Permanently deletes this user. Their audit history is kept. ' +
            'Prefer Disable if they might need access again.',
          confirmLabel: 'Delete Permanently',
          danger: true,
        },
        'DELETE',
        `/api/v1/admin/users/${encodeURIComponent(user.id)}`
      );
      if (ok) await load();
    });
  });

  document.querySelectorAll<HTMLButtonElement>('button[data-revoke]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      showError('links', null);
      const res = await fetch(`/api/v1/admin/invites/${encodeURIComponent(btn.dataset.revoke ?? '')}`, {
        method: 'DELETE',
      });
      if (!res.ok) {
        const json = await res.json().catch(() => ({}));
        showError('links', json.error ?? `Revoke failed (HTTP ${res.status})`);
      }
      await load();
    });
  });
}

document.getElementById('invite-form')?.addEventListener('submit', async (e) => {
  e.preventDefault();
  const emailInput = document.getElementById('invite-email') as HTMLInputElement;
  const role = (document.getElementById('invite-role') as HTMLSelectElement).value;
  const email = emailInput.value.trim();
  if (!email) return;

  const result = await confirmAndSend(
    'invite',
    {
      title: 'Create invitation',
      description: `Invite ${email} as ${role}.`,
      confirmLabel: 'Create Link',
    },
    'POST',
    '/api/v1/admin/invites',
    { email, role }
  );
  if (!result) return;
  emailInput.value = '';
  await openLinkModal({
    title: 'Invitation link',
    description: `Send this to ${email} over a trusted channel. It works once and expires in 24 hours.`,
    link: String(result.link),
  });
  await load();
});

/** Loads the users tab; called by settings.ts for admins only. */
export function initUsersTab(): void {
  fetchMe().then((m) => {
    me = m;
  });
  load();
}
