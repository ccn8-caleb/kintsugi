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
 * Opens the summary settings: choose and order cards (everyone) and, for
 * admins, the hosting cost inputs. Resolves to the updated dashboard, or null
 * if cancelled.
 */
export async function openDashboardSettings(current: Dashboard, me: Operator | null): Promise<Dashboard | null> {
  const { dialog, form, titleEl, descEl, fieldsEl, submitBtn, cancelBtn, closeXBtn } = getModalElements();
  const isAdmin = me?.role === 'admin';
  const costRes = await json<{ configured: boolean; cost: HostingCost }>('GET', '/api/v1/settings/hosting-cost');
  const cost: HostingCost = costRes.data.cost ?? { powerWatts: 0, pricePerKwh: 0, currency: 'USD', fixedMonthly: 0, fixedNote: '' };
  if (!costRes.data.configured) cost.currency ||= 'USD';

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
    <fieldset class="fieldset" id="dash-cost">
      <legend>Hosting cost estimate</legend>
      <p class="muted meta intro" id="dash-cost-help"></p>
      <div class="cost-grid">
        <label class="field"><span class="muted">Average power draw (W)</span><input type="number" min="0" step="1" id="cost-watts" /></label>
        <label class="field"><span class="muted">Electricity price per kWh</span><input type="number" min="0" step="0.001" id="cost-price" /></label>
        <label class="field"><span class="muted">Currency</span><input id="cost-currency" maxlength="3" class="mono" placeholder="USD" /></label>
        <label class="field"><span class="muted">Fixed monthly costs</span><input type="number" min="0" step="0.01" id="cost-fixed" /></label>
      </div>
      <label class="field"><span class="muted">Fixed costs cover</span><input id="cost-note" maxlength="200" placeholder="e.g. internet, hardware financing, colocation" /></label>
      <p class="muted" id="cost-estimate"></p>
    </fieldset>
    <ul class="problem-list" id="dash-problems" hidden></ul>
  `;
  const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
  const picker = $<HTMLUListElement>('dash-picker');
  const costInputs = {
    watts: $<HTMLInputElement>('cost-watts'),
    price: $<HTMLInputElement>('cost-price'),
    currency: $<HTMLInputElement>('cost-currency'),
    fixed: $<HTMLInputElement>('cost-fixed'),
    note: $<HTMLInputElement>('cost-note'),
  };
  costInputs.watts.value = String(cost.powerWatts || '');
  costInputs.price.value = String(cost.pricePerKwh || '');
  costInputs.currency.value = cost.currency;
  costInputs.fixed.value = String(cost.fixedMonthly || '');
  costInputs.note.value = cost.fixedNote ?? '';
  Object.values(costInputs).forEach((i) => (i.disabled = !isAdmin));
  $('dash-cost-help').textContent = isAdmin
    ? 'Monthly estimate = power (W) ÷ 1000 × 730 hours × price per kWh + fixed costs. Use the combined average draw of your hosts (a smart plug or UPS readout is the easiest source).'
    : 'Set by an admin. Monthly estimate = power × 730 hours × price per kWh + fixed costs.';

  const readCost = (): HostingCost => ({
    powerWatts: Number(costInputs.watts.value || 0),
    pricePerKwh: Number(costInputs.price.value || 0),
    currency: costInputs.currency.value.trim().toUpperCase(),
    fixedMonthly: Number(costInputs.fixed.value || 0),
    fixedNote: costInputs.note.value.trim(),
  });
  const showEstimate = () => {
    const c = readCost();
    const kwh = (c.powerWatts / 1000) * 730;
    const total = kwh * c.pricePerKwh + c.fixedMonthly;
    $('cost-estimate').textContent = `≈ ${total.toFixed(2)} ${c.currency || ''} per month (${kwh.toFixed(0)} kWh)`;
  };
  $('dash-cost').addEventListener('input', showEstimate);
  showEstimate();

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
  const original = JSON.stringify(readCost());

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
      if (isAdmin && JSON.stringify(readCost()) !== original) {
        const saved = await json('PUT', '/api/v1/settings/hosting-cost', readCost());
        if (!saved.ok) return showProblems(saved.problems?.length ? saved.problems : [saved.error ?? 'Could not save the cost settings']);
      }
      const isDefaultOrder = reset && chosen.join() === 'containers,policy_violations,last_scan,monthly_cost';
      const saved = await json<Dashboard>('PUT', '/api/v1/me/dashboard', isDefaultOrder ? { reset: true } : { cards: chosen });
      if (!saved.ok) return showProblems([saved.error ?? 'Could not save the layout']);
      cleanup(saved.data);
    };
    dialog.showModal();
  });
}
