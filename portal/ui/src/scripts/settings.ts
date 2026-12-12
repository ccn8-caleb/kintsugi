// portal/ui/src/scripts/settings.ts — /settings: hash-addressed tabs, shown by role.
import { fetchMe, type Operator } from '../lib/api';
import { initBrandingTab } from './settings-branding';
import { initCostsTab } from './settings-costs';
import { initEnvironmentsTab } from './settings-environments';
import { initGitHubTab } from './settings-github';
import { initIntegrationsTab } from './settings-integrations';
import { initPoliciesTab } from './settings-policies';
import { initTokensTab } from './settings-tokens';
import { initUsersTab } from './settings-users';

const RANK: Record<string, number> = { viewer: 0, operator: 1, admin: 2 };
const tabs = [...document.querySelectorAll<HTMLAnchorElement>('.settings-tabs [data-tab]')];
const started = new Set<string>();

function allowed(tab: HTMLAnchorElement, me: Operator): boolean {
  const min = tab.dataset.minRole;
  return !min || RANK[me.role] >= RANK[min];
}

function show(me: Operator): void {
  const visible = tabs.filter((t) => allowed(t, me));
  const wanted = location.hash.slice(1);
  const current = visible.find((t) => t.dataset.tab === wanted) ?? visible[0];
  for (const tab of tabs) {
    const selected = tab === current;
    tab.setAttribute('aria-selected', String(selected));
    tab.classList.toggle('active', selected);
    document.getElementById(`tab-${tab.dataset.tab}`)!.hidden = !selected;
  }
  const name = current.dataset.tab!;
  if (started.has(name)) return;
  started.add(name);
  const isAdmin = me.role === 'admin';
  if (name === 'users') initUsersTab();
  if (name === 'environments') initEnvironmentsTab(isAdmin);
  if (name === 'policies') initPoliciesTab(me);
  if (name === 'costs') initCostsTab(isAdmin);
  if (name === 'github') initGitHubTab(isAdmin);
  if (name === 'branding') initBrandingTab(isAdmin);
  if (name === 'tokens') initTokensTab();
  if (name === 'integrations') initIntegrationsTab();
}

fetchMe().then((me) => {
  if (!me) return;
  const isAdmin = me.role === 'admin';
  for (const tab of tabs) tab.hidden = !allowed(tab, me);
  // Read-only for non-admins: hide edit controls, explain why.
  document.querySelectorAll<HTMLElement>('#tab-environments .admin-only, #tab-costs .admin-only, #tab-github .admin-only, #tab-branding .admin-only').forEach((el) => (el.hidden = !isAdmin));
  document.querySelectorAll<HTMLElement>('.read-only-note').forEach((el) => (el.hidden = isAdmin));
  show(me);
  window.addEventListener('hashchange', () => show(me));
});
