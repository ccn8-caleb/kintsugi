// How the Overview's summary cards are drawn: three views of the same cards,
// chosen in Customize and saved per user. No DOM here, so it's unit tested.
import { html, type SafeHtml } from './html';

export interface Meter {
  percent: number;
  count?: number;
  bad?: number;
}

/** The one thing behind a value: Busiest, shop-api-1, 24%. */
export interface Subject {
  label: string;
  name: string;
  value: string;
}

export interface SummaryCard {
  id: string;
  title: string;
  value: string;
  detail: string;
  tone: 'ok' | 'warn' | 'fail' | 'neutral';
  group: string;
  subject?: Subject;
  meter?: Meter;
}

/** The views, in the order Customize lists them. The server's list is dashboardViews. */
export const DASHBOARD_VIEWS = [
  { id: 'quiet', title: 'Quiet', description: 'Plain tiles. Colour only on the ones that need attention.' },
  { id: 'meters', title: 'Meters', description: 'Quiet, plus a small bar wherever a number has a limit.' },
  { id: 'grouped', title: 'Grouped', description: 'What needs attention first, then the figures by topic.' },
] as const;

export type DashboardView = (typeof DASHBOARD_VIEWS)[number]['id'];
export const DEFAULT_VIEW: DashboardView = 'meters';

export const isDashboardView = (v: string): v is DashboardView => DASHBOARD_VIEWS.some((d) => d.id === v);

// Colour is never the only sign: these tones also get a word and a shape.
const STATE: Partial<Record<SummaryCard['tone'], string>> = { warn: 'Check', fail: 'Act on this' };

/** More items than this draw as one split bar: separate segments would be slivers. */
const MAX_SEGMENTS = 20;

/** Cards that need attention, the worst first; otherwise in the user's order. */
export function needsAttention(cards: SummaryCard[]): SummaryCard[] {
  return [...cards.filter((c) => c.tone === 'fail'), ...cards.filter((c) => c.tone === 'warn')];
}

/** Cards by group. Groups and cards both follow the user's order. */
export function byGroup(cards: SummaryCard[]): [string, SummaryCard[]][] {
  const groups = new Map<string, SummaryCard[]>();
  for (const c of cards) groups.set(c.group, [...(groups.get(c.group) ?? []), c]);
  return [...groups];
}

const width = (pct: number) => `width: ${Math.min(100, Math.max(0, pct)).toFixed(1)}%`;

// Decorative: the value and detail say the same in words.
function meter(m: Meter | undefined): SafeHtml | null {
  if (!m) return null;
  const bad = m.bad ?? 0;
  if (m.count && m.count <= MAX_SEGMENTS) {
    return html`<span class="stat-meter segments" aria-hidden="true">${Array.from({ length: m.count }, (_, i) => html`<i class="${i >= m.count! - bad ? 'bad' : 'good'}"></i>`)}</span>`;
  }
  if (m.count) {
    return html`<span class="stat-meter" aria-hidden="true"><i class="good" style="${width(m.percent)}"></i><i class="bad" style="${width(100 - m.percent)}"></i></span>`;
  }
  return html`<span class="stat-meter" aria-hidden="true"><i style="${width(m.percent)}"></i></span>`;
}

// The name sits in a chip, so its dashes and digits don't run into the text. It
// shortens with … rather than widen the card; the title has it in full.
const subject = (s: Subject | undefined) =>
  s
    ? html`<span class="stat-subject"><span class="stat-subject-label">${s.label}</span> <code title="${s.name}">${s.name}</code> <span class="stat-subject-value">${s.value}</span></span>`
    : null;

const detail = (c: SummaryCard) => (c.detail ? html`<span class="stat-detail">${c.detail}</span>` : null);

// Cards are buttons: clicking one opens its details over the page (data-open-card).
// Spans, not divs, because a button may only hold phrasing content.
const tile = (c: SummaryCard, withMeter: boolean) => html`
  <button type="button" class="stat-tile tone-${c.tone}" id="card-${c.id}" data-card="${c.id}" data-open-card="${c.id}" aria-haspopup="dialog">
    <span class="stat-label">${c.title}</span>
    <span class="stat-value">${c.value}</span>
    ${withMeter ? meter(c.meter) : null}
    ${subject(c.subject)}
    ${detail(c)}
    ${STATE[c.tone] ? html`<span class="stat-state">${STATE[c.tone]}</span>` : null}
  </button>
`;

const row = (c: SummaryCard) => html`
  <button type="button" class="stat-row tone-${c.tone}" id="card-${c.id}" data-card="${c.id}" data-open-card="${c.id}" aria-haspopup="dialog">
    <span class="stat-label">${c.title}</span>
    <span class="stat-value">${c.value}</span>
    ${meter(c.meter)}
    ${subject(c.subject)}
    ${detail(c)}
  </button>
`;

function attention(cards: SummaryCard[]): SafeHtml {
  const list = needsAttention(cards);
  if (list.length === 0) return html`<section class="card stat-attention tone-ok"><h3>Nothing needs attention</h3></section>`;
  return html`
    <section class="card stat-attention ${list[0].tone === 'fail' ? 'tone-fail' : 'tone-warn'}">
      <h3>${list.length === 1 ? '1 thing needs attention' : `${list.length} things need attention`}</h3>
      <ul>${list.map((c) => html`<li class="tone-${c.tone}"><button type="button" id="attention-${c.id}" data-open-card="${c.id}" aria-haspopup="dialog"><strong>${c.title}:</strong> ${c.value}${c.detail ? ` · ${c.detail}` : null}</button></li>`)}</ul>
    </section>
  `;
}

/** The summary in the given view. The container carries the view in data-view. */
export function summaryHtml(cards: SummaryCard[], view: DashboardView): SafeHtml {
  if (view !== 'grouped') return html`${cards.map((c) => tile(c, view === 'meters'))}`;
  return html`
    ${attention(cards)}
    ${byGroup(cards).map(([name, list]) => html`<section class="card stat-group"><h3>${name}</h3>${list.map(row)}</section>`)}
  `;
}
