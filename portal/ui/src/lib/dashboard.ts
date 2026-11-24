// Overview summary cards: rendering and the "Customize" settings modal.
import type { Operator } from './api';
import { html, setHtml } from './html';
import { getModalElements } from './modal';

export interface SummaryCard {
  id: string;
  title: string;
  value: string;
  detail: string;
  tone: 'ok' | 'warn' | 'fail' | 'neutral';
}

interface CardDef {
  id: string;
  title: string;
  description: string;
}

export interface Dashboard {
  cards: SummaryCard[];
  layout: string[];
  isDefault: boolean;
  catalog: CardDef[];
  maxCards: number;
}

export interface HostingCost {
  powerWatts: number;
  pricePerKwh: number;
  currency: string;
  fixedMonthly: number;
  fixedNote: string;
}

const TONE_CLASS: Record<SummaryCard['tone'], string> = { ok: 'tone-celadon', fail: 'tone-vermilion', warn: 'tone-amber', neutral: '' };

async function json<T>(method: string, url: string, body?: unknown): Promise<{ ok: boolean; data: T; error?: string; problems?: string[] }> {
  const res = await fetch(url, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  return { ok: res.ok, data: data as T, error: data.error, problems: data.problems };
}

export const fetchDashboard = () => json<Dashboard>('GET', '/api/v1/dashboard');

export function renderSummaryCards(container: HTMLElement, cards: SummaryCard[]): void {
  container.setAttribute('aria-busy', 'false');
  setHtml(
    container,
    cards.length === 0
      ? html`<p class="muted summary-empty">No summary cards selected. Use <strong>⚙ Customize</strong> to add some.</p>`
      : cards.map(
          (c) => html`
            <div class="ceramic-stat ${TONE_CLASS[c.tone] ?? ''}" data-card="${c.id}">
              <div class="stat-label">${c.title}</div>
              <div class="stat-value">${c.value}</div>
              <div class="stat-detail">${c.detail}</div>
            </div>
          `
        )
  );
}

// ---- Settings modal --------------------------------------------------------------------

/**
 * Opens the summary settings: choose and order cards. (Hosting cost lives in
 * Settings → Costs.) Resolves to the updated dashboard, or null
 * if cancelled.
 */
export async function openDashboardSettings(current: Dashboard, me: Operator | null): Promise<Dashboard | null> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();
  const isAdmin = me?.role === 'admin';

  // Working copy: chosen cards in order, then the rest of the catalog.
  let chosen = [...current.layout];
  const byId = new Map(current.catalog.map((c) => [c.id, c]));

  titleEl.textContent = 'Customize summary';
  descEl.textContent = `Choose up to ${current.maxCards} cards and their order. Your layout is saved to your account.`;
  submitBtn.textContent = 'Save';
  form.classList.add('wide');

  fieldsEl.innerHTML = `
    <div class="btn-row"><strong id="dash-count"></strong>
      <button type="button" class="btn-ceramic btn-subtle" id="dash-reset">Reset to default</button></div>
    <ul class="card-picker" id="dash-picker"></ul>
    <p class="muted meta" id="dash-cost-link" hidden>Hosting cost inputs are in <a href="/settings#costs">Settings → Costs</a>.</p>
    <ul class="problem-list" id="dash-problems" hidden></ul>
  `;
  const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
  const picker = $<HTMLUListElement>('dash-picker');
  $('dash-cost-link').hidden = !isAdmin;

  const drawPicker = () => {
    const rest = current.catalog.filter((c) => !chosen.includes(c.id));
    const items = [...chosen.map((id) => byId.get(id)!).filter(Boolean), ...rest];
    setHtml(
      picker,
      items.map((c) => {
        const index = chosen.indexOf(c.id);
        const isChosen = index >= 0;
        return html`
          <li class="${isChosen ? 'chosen' : ''}">
            <label>
              <input type="checkbox" data-toggle-card="${c.id}" ${isChosen ? html`checked` : ''}
                ${!isChosen && chosen.length >= current.maxCards ? html`disabled` : ''} />
              <span><strong>${c.title}</strong><br /><span class="muted meta">${c.description}</span></span>
            </label>
            ${isChosen
              ? html`<button type="button" class="btn-ceramic btn-subtle" data-move-card="${c.id}:-1" aria-label="Move ${c.title} up" ${index === 0 ? html`disabled` : ''}>↑</button>
                     <button type="button" class="btn-ceramic btn-subtle" data-move-card="${c.id}:1" aria-label="Move ${c.title} down" ${index === chosen.length - 1 ? html`disabled` : ''}>↓</button>`
              : ''}
          </li>
        `;
      })
    );
    $('dash-count').textContent = `${chosen.length} of ${current.maxCards} cards`;
  };
  picker.addEventListener('change', (e) => {
    const box = e.target as HTMLInputElement;
    const id = box.dataset.toggleCard;
    if (!id) return;
    chosen = box.checked ? [...chosen, id] : chosen.filter((c) => c !== id);
    drawPicker();
  });
  picker.addEventListener('click', (e) => {
    const move = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-move-card]')?.dataset.moveCard;
    if (!move) return;
    const [id, dir] = move.split(':');
    const i = chosen.indexOf(id);
    const j = i + Number(dir);
    if (i < 0 || j < 0 || j >= chosen.length) return;
    [chosen[i], chosen[j]] = [chosen[j], chosen[i]];
    drawPicker();
  });
  let reset = false;
  $('dash-reset').addEventListener('click', () => {
    reset = true;
    chosen = current.catalog.filter((c) => ['containers', 'policy_violations', 'last_scan', 'monthly_cost'].includes(c.id)).map((c) => c.id);
    drawPicker();
  });
  drawPicker();

  const problemsEl = $<HTMLUListElement>('dash-problems');
  const showProblems = (list: string[]) => {
    problemsEl.hidden = list.length === 0;
    problemsEl.replaceChildren(...list.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
  };

  return new Promise((resolve) => {
    const cleanup = (value: Dashboard | null) => {
      fieldsEl.innerHTML = '';
      form.classList.remove('wide');
      form.onsubmit = null;
      cancelBtn.onclick = null;
      closeXBtn.onclick = null;
      dialog.oncancel = null;
      if (dialog.open) dialog.close();
      resolve(value);
    };
    cancelBtn.onclick = () => cleanup(null);
    closeXBtn.onclick = () => cleanup(null);
    dialog.oncancel = (e) => {
      e.preventDefault();
      cleanup(null);
    };
    form.onsubmit = async (e) => {
      e.preventDefault();
      showProblems([]);
      const isDefaultOrder = reset && chosen.join() === 'containers,policy_violations,last_scan,monthly_cost';
      const saved = await json<Dashboard>('PUT', '/api/v1/me/dashboard', isDefaultOrder ? { reset: true } : { cards: chosen });
      if (!saved.ok) return showProblems([saved.error ?? 'Could not save the layout']);
      cleanup(saved.data);
    };
    dialog.showModal();
  });
}
