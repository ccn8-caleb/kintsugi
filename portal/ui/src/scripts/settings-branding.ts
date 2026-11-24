// Settings → Branding: portal name and sign-in message (admins edit; everyone can read).
import { fetchBranding, type Branding } from '../lib/branding';

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

export async function initBrandingTab(isAdmin: boolean): Promise<void> {
  const name = $<HTMLInputElement>('brand-name');
  const message = $<HTMLTextAreaElement>('brand-message');
  const problems = $<HTMLUListElement>('brand-problems');
  const status = $('brand-status');

  const current = await fetchBranding();
  name.value = current?.name ?? '';
  message.value = current?.loginMessage ?? '';
  name.disabled = message.disabled = !isAdmin;

  const form = $<HTMLFormElement>('brand-form');
  form.addEventListener('input', () => (status.textContent = ''));
  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    problems.hidden = true;
    const res = await fetch('/api/v1/settings/branding', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: name.value, loginMessage: message.value }),
    });
    const body = (await res.json().catch(() => ({}))) as Partial<Branding> & { error?: string; problems?: string[] };
    if (!res.ok) {
      const list = body.problems?.length ? body.problems : [body.error ?? `Could not save (HTTP ${res.status})`];
      problems.replaceChildren(...list.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
      problems.hidden = false;
      return;
    }
    name.value = body.name ?? name.value;
    message.value = body.loginMessage ?? '';
    status.textContent = 'Saved.';
    window.dispatchEvent(new CustomEvent('kintsugi:branding-changed', { detail: body.name }));
  });
}
