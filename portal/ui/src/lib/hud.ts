// HUD mode's logic: what changed between two refreshes, and how to fill a
// screen with the cards. No DOM here (scripts/hud.ts has that), so it's unit tested.
import { html, type SafeHtml } from './html';
import type { SummaryCard } from './summary-cards';

export interface Change {
  id: string;
  title: string;
  from: string;
  to: string;
  detail: string;
  kind: 'fail' | 'warn' | 'ok' | 'neutral';
  at: Date;
}

// Cards that count things: any new number is a change. The rest are
// measurements (CPU, memory, rates, ages) that move all the time, so only
// crossing a threshold counts.
const COUNTS = new Set(['containers', 'policy_violations', 'compliance', 'pull_requests', 'templates', 'users']);
// Counts over a moving window fall as old items leave it. That isn't news; a rise is.
const WINDOWED = new Set(['pipelines', 'audit_events', 'sign_ins']);

const RANK = { ok: 0, neutral: 0, warn: 1, fail: 2 };

function changed(a: SummaryCard, b: SummaryCard): boolean {
  if (RANK[a.tone] !== RANK[b.tone]) return true;
  if (COUNTS.has(b.id)) return a.value !== b.value || a.detail !== b.detail;
  if (WINDOWED.has(b.id)) return Number(b.value) > Number(a.value);
  return b.id === 'last_scan' && b.value === 'just now' && a.value !== b.value;
}

/** The changes worth an alert, the worst first. Cards that are only in one of the lists are ignored. */
export function diffCards(before: SummaryCard[], after: SummaryCard[], at: Date): Change[] {
  const old = new Map(before.map((c) => [c.id, c]));
  return after
    .flatMap((c): Change[] => {
      const a = old.get(c.id);
      if (!a || !changed(a, c)) return [];
      const recovered = RANK[c.tone] < RANK[a.tone];
      const kind = c.tone === 'fail' || c.tone === 'warn' ? c.tone : recovered ? 'ok' : 'neutral';
      return [{ id: c.id, title: c.title, from: a.value, to: c.value, detail: c.detail, kind, at }];
    })
    .sort((a, b) => RANK[b.kind] - RANK[a.kind]);
}

/** Readable tiles need about this much room, in CSS pixels, at scale 1. */
const TILE = { width: 230, height: 192 };
export const MIN_SCALE = 0.8;
const MAX_SCALE = 3;

/** Columns, rows and text scale that fill width × height with the largest tiles. */
export function hudLayout(count: number, width: number, height: number, gap: number): { cols: number; rows: number; scale: number } {
  let best = { cols: 1, rows: Math.max(1, count), scale: 0 };
  for (let cols = 1; cols <= Math.max(1, count); cols++) {
    const rows = Math.ceil(count / cols) || 1;
    const scale = Math.min((width - gap * (cols - 1)) / cols / TILE.width, (height - gap * (rows - 1)) / rows / TILE.height);
    if (scale > best.scale) best = { cols, rows, scale };
  }
  // Too small to read: keep normal text and scroll instead.
  if (best.scale < MIN_SCALE) {
    const fitting = Math.max(2, Math.floor((width + gap) / (TILE.width + gap)));
    return { cols: Math.max(1, Math.min(count, fitting)), rows: 0, scale: 1 };
  }
  return { ...best, scale: Math.min(MAX_SCALE, best.scale) };
}

/** More changes than this are summed up, so the bar stays one glance long. */
export const MAX_SHOWN = 4;

const time = (d: Date) => d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

/** The alert bar: the newest changes since `since`, each opening its card, or that there are none. */
export function alertsHtml(changes: Change[], since: Date): SafeHtml {
  if (changes.length === 0) return html`<span>No changes since ${time(since)}</span>`;
  const more = changes.length - MAX_SHOWN;
  return html`
    <ul>
      ${changes.slice(0, MAX_SHOWN).map(
        (c) => html`<li class="tone-${c.kind}"><button type="button" data-open-card="${c.id}" aria-haspopup="dialog">
          <time>${time(c.at)}</time> <strong>${c.title}</strong>
          ${c.from === c.to ? c.to : `${c.from} → ${c.to}`}${c.detail ? ` · ${c.detail}` : ''}${c.kind === 'ok' ? ' · recovered' : ''}
        </button></li>`
      )}
    </ul>
    ${more > 0 ? html`<span>+${more} earlier</span>` : ''}
    <button type="button" class="btn-ceramic btn-subtle" id="hud-clear">Clear</button>
  `;
}
