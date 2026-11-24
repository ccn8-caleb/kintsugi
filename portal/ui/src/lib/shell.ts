// Behaviour for the page frame shared by every dashboard page (header, sidebar,
// command drawer, mobile dock). Started once by ControlTowerLayout.astro; page
// scripts only render their own content.
import { fetchMe, fetchOverview, type Operator } from './api';
import { bindCommandDrawer, showCommandDrawer } from './drawer';
import { fetchEnvironments, saveSelectedEnvironment, savedEnvironment } from './environments';
import { openRepoSettingsModal } from './modal';
import { bindThemeToggle } from './theme';
import { buildVscodeFileUri, getHostOS, getRepoRoot } from './vscode';

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T | null;

export function initShell(): void {
  bindThemeToggle(byId<HTMLButtonElement>('theme-toggle'));
  bindCommandDrawer();
  bindRepoControls();
  bindEnvironmentFilter();
  bindMobileNav();
  bindMobileDock();

  // Forms marked data-no-submit are driven by script; stop Enter from reloading the page.
  document.addEventListener('submit', (e) => {
    if (e.target instanceof HTMLFormElement && e.target.hasAttribute('data-no-submit')) e.preventDefault();
  });

  byId('logout-btn')?.addEventListener('click', async () => {
    await fetch('/api/v1/auth/logout', { method: 'POST' });
    window.location.href = '/login';
  });

  fetchMe().then((me) => me && renderIdentity(me));
}

function renderIdentity(me: Operator): void {
  const operatorBadge = byId('operator-badge');
  if (operatorBadge) operatorBadge.textContent = `${me.email} (${me.role})`;

  const twoFaBadge = byId('twofa-status-badge');
  if (twoFaBadge) {
    twoFaBadge.textContent = me.twoFaEnforced ? '2FA Enforced' : '2FA Off (Dev Bypass)';
    twoFaBadge.classList.toggle('badge-2fa-off', !me.twoFaEnforced);
  }
}

/**
 * Fills the header environment filter from Settings and restores the last choice.
 * Pages re-render on its "change" event (onViewChange), which fires once loaded,
 * and again when Settings saves new environments ("kintsugi:environments-changed").
 */
function bindEnvironmentFilter(): void {
  const select = byId<HTMLSelectElement>('env-filter');
  if (!select) return;
  select.addEventListener('change', () => saveSelectedEnvironment(select.value));
  const fill = (refresh: boolean) =>
    fetchEnvironments(refresh).then((settings) => {
      if (!settings) return;
      select.replaceChildren(new Option('All Envs', 'all'), ...settings.environments.map((env) => new Option(env.name, env.slug)));
      const saved = savedEnvironment();
      select.value = settings.environments.some((e) => e.slug === saved) ? saved : 'all';
      select.dispatchEvent(new Event('change'));
    });
  fill(false);
  window.addEventListener('kintsugi:environments-changed', () => fill(true));
}

/** Header Local Path button; the pop-up sets the repo root and host OS used in vscode:// links. */
function bindRepoControls(): void {
  const rootBtn = byId<HTMLButtonElement>('vscode-root-btn');
  if (!rootBtn) return;

  const sync = () => {
    const os = getHostOS() === 'windows' ? 'Windows' : 'Linux / macOS';
    rootBtn.title = `Local path (${os}): ${getRepoRoot()}`;
  };
  sync();
  window.addEventListener('kintsugi:repo-settings-changed', sync);
  rootBtn.addEventListener('click', () => openRepoSettingsModal());
}

/** Slide-over sidebar on small screens. */
function bindMobileNav(): void {
  const sidebar = byId('app-sidebar');
  const backdrop = byId('drawer-backdrop');
  byId('mobile-menu-btn')?.addEventListener('click', () => {
    sidebar?.classList.toggle('open');
    backdrop?.classList.toggle('open');
  });
  backdrop?.addEventListener('click', () => {
    sidebar?.classList.remove('open');
    backdrop.classList.remove('open');
  });

  // Phones: the header has room only for the menu, brandmark, theme and sign-out,
  // so the environment filter moves into the drawer (same element, so its value
  // and listeners come along) and back when the screen widens.
  const envFilter = byId('env-filter');
  const slot = byId('sidebar-controls');
  const home = envFilter?.parentElement;
  const nextSibling = envFilter?.nextElementSibling ?? null;
  if (!envFilter || !slot || !home) return;
  const phone = window.matchMedia('(max-width: 640px)');
  const place = () => {
    if (phone.matches) slot.append(envFilter);
    else home.insertBefore(envFilter, nextSibling);
  };
  place();
  phone.addEventListener('change', place);
}

/** Quick actions pinned to the bottom of the screen on mobile. */
function bindMobileDock(): void {
  byId('dock-connect-btn')?.addEventListener('click', async () => {
    const cluster = (await fetchOverview())?.clusters[0];
    if (cluster) {
      showCommandDrawer({ title: `Connect to ${cluster.name}`, detail: cluster.connectPrereq, command: cluster.connectCommand });
    }
  });

  byId('dock-logs-btn')?.addEventListener('click', async () => {
    const container = (await fetchOverview())?.dockerWatch?.containers[0];
    if (container) {
      showCommandDrawer({
        title: `Tail Logs — ${container.name}`,
        detail: `Container ${container.id} (${container.image}) · ${container.status}`,
        command: container.logsCommand,
      });
    }
  });

  byId('dock-vscode-btn')?.addEventListener('click', () => {
    window.location.href = buildVscodeFileUri();
  });
}
