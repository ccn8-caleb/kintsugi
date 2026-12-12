// HUD mode: the summary cards fill the screen, with a bar of what changed
// since it opened. Same elements as the Overview, so clicking a card still works.
import { setHtml } from '../lib/html';
import { alertsHtml, diffCards, hudLayout, MIN_SCALE, type Change } from '../lib/hud';
import type { SummaryCard } from '../lib/summary-cards';

const REFRESH_MS = 15_000; // as often as containers are sampled
const KEPT = 50;

const byId = (id: string) => document.getElementById(id)!;

export interface Hud {
  readonly active: boolean;
  /** After each successful refresh and redraw. */
  refreshed(before: SummaryCard[], after: SummaryCard[]): void;
  /** The cards on screen are old: say so instead of hiding them. */
  failed(reason: string): void;
}

/** `refresh` loads and draws the cards; `redraw` only draws them (HUD has its own style). */
export function createHud(refresh: () => Promise<void>, redraw: () => void): Hud {
  const root = byId('hud');
  const button = byId('hud-btn');
  const cards = byId('summary-cards');
  const dialog = byId('kintsugi-modal') as HTMLDialogElement;

  let active = false;
  let changes: Change[] = [];
  let since = new Date();
  let updated = since;
  let timer = 0;
  let behind: HTMLElement[] = [];
  let wakeLock: WakeLockSentinel | null = null;

  const drawAlerts = () => setHtml(byId('hud-alerts'), alertsHtml(changes, since));
  const drawUpdated = (text: string, stale: boolean) => {
    const el = byId('hud-updated');
    el.textContent = text;
    el.classList.toggle('stale', stale);
  };

  function fit(): void {
    if (!active) return;
    const tiles = [...cards.querySelectorAll('.stat-tile')];
    const s = getComputedStyle(cards);
    const { cols, rows, scale } = hudLayout(tiles.length, cards.clientWidth, cards.clientHeight, parseFloat(s.columnGap) || 0);
    cards.style.gridTemplateColumns = `repeat(${cols}, minmax(0, 1fr))`;
    cards.style.gridTemplateRows = rows ? `repeat(${rows}, minmax(0, 1fr))` : '';
    cards.style.setProperty('--hud-scale', scale.toFixed(3));
    // Text that wraps more than usual needs a little less.
    for (let k = scale * 0.95; rows && k >= MIN_SCALE * 0.9 && tiles.some((t) => t.scrollHeight > t.clientHeight + 1); k *= 0.95) {
      cards.style.setProperty('--hud-scale', k.toFixed(3));
    }
  }

  // Keeps a wall display from going dark. Browsers drop it when the page is hidden.
  async function keepAwake(): Promise<void> {
    try {
      const lock = await navigator.wakeLock?.request('screen');
      if (active) wakeLock = lock ?? null;
      else await lock?.release();
    } catch {
      // not allowed or not supported: the screen follows its own settings
    }
  }

  function enter(): void {
    active = true;
    changes = [];
    since = updated = new Date();
    root.classList.add('hud');
    document.body.classList.add('hud-open');
    byId('hud-btn-label').textContent = 'Exit HUD';
    byId('hud-bar').hidden = false;
    // Everything behind the HUD is out of reach, except the dialog cards open.
    for (let el: HTMLElement = root; el !== document.body && el.parentElement; el = el.parentElement) {
      for (const sibling of el.parentElement.children) {
        if (sibling === el || sibling.contains(dialog) || !(sibling instanceof HTMLElement) || sibling.inert) continue;
        sibling.inert = true;
        behind.push(sibling);
      }
    }
    drawAlerts();
    drawUpdated('', false);
    redraw();
    fit();
    // Without fullscreen (iPhone, or refused) the HUD still fills the window.
    document.documentElement.requestFullscreen?.().catch(() => {});
    void keepAwake();
    void refresh();
    timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') void refresh();
    }, REFRESH_MS);
  }

  function leave(): void {
    if (!active) return;
    active = false;
    clearInterval(timer);
    root.classList.remove('hud');
    document.body.classList.remove('hud-open');
    byId('hud-btn-label').textContent = 'HUD';
    byId('hud-bar').hidden = true;
    cards.removeAttribute('style');
    behind.forEach((el) => (el.inert = false));
    behind = [];
    void wakeLock?.release();
    wakeLock = null;
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    redraw();
    button.focus();
  }

  button.addEventListener('click', () => (active ? leave() : enter()));
  // Escape leaves the browser's fullscreen without a key event. With a pop-up
  // open it should only close that, so the HUD stays, filling the window.
  document.addEventListener('fullscreenchange', () => {
    if (!active || document.fullscreenElement) return;
    if (dialog.open) byId('modal-cancel-x').click();
    else leave();
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && active && !dialog.open) leave();
  });
  // The command drawer is on the page behind.
  dialog.addEventListener('click', (e) => {
    if ((e.target as Element).closest('[data-modal-commands]')) leave();
  });
  byId('hud-alerts').addEventListener('click', (e) => {
    if (!(e.target as Element).closest('#hud-clear')) return;
    changes = [];
    since = new Date();
    drawAlerts();
    button.focus();
  });
  document.addEventListener('visibilitychange', () => {
    if (active && document.visibilityState === 'visible') {
      void keepAwake();
      void refresh();
    }
  });
  new ResizeObserver(fit).observe(cards);

  return {
    get active() {
      return active;
    },
    refreshed(before, after) {
      if (!active) return;
      const now = (updated = new Date());
      const found = diffCards(before, after, now);
      if (found.length > 0) {
        changes = [...found, ...changes].slice(0, KEPT);
        drawAlerts();
      }
      // Outlined until the next refresh.
      for (const c of found) document.getElementById(`card-${c.id}`)?.classList.add('changed');
      drawUpdated(`Updated ${now.toLocaleTimeString()}`, false);
      fit();
    },
    failed(reason) {
      if (active && !byId('hud-updated').classList.contains('stale')) {
        drawUpdated(`⚠ Not updating since ${updated.toLocaleTimeString()}: ${reason}`, true);
      }
    },
  };
}
