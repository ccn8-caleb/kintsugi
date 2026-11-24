// Settings → Costs: the hosting cost estimate behind the Overview's monthly cost card.
import type { HostingCost } from '../lib/dashboard';

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

export async function initCostsTab(isAdmin: boolean): Promise<void> {
  const form = $<HTMLFormElement>('cost-form');
  const inputs = {
    watts: $<HTMLInputElement>('cost-watts'),
    price: $<HTMLInputElement>('cost-price'),
    currency: $<HTMLInputElement>('cost-currency'),
    fixed: $<HTMLInputElement>('cost-fixed'),
    note: $<HTMLInputElement>('cost-note'),
  };
  const problems = $<HTMLUListElement>('cost-problems');
  const status = $('cost-status');

  const res = await fetch('/api/v1/settings/hosting-cost');
  const data = res.ok ? ((await res.json()) as { configured: boolean; cost: HostingCost }) : null;
  const cost = data?.cost ?? { powerWatts: 0, pricePerKwh: 0, currency: 'USD', fixedMonthly: 0, fixedNote: '' };
  inputs.watts.value = String(cost.powerWatts || '');
  inputs.price.value = String(cost.pricePerKwh || '');
  inputs.currency.value = cost.currency || 'USD';
  inputs.fixed.value = String(cost.fixedMonthly || '');
  inputs.note.value = cost.fixedNote ?? '';
  Object.values(inputs).forEach((i) => (i.disabled = !isAdmin));

  const read = (): HostingCost => ({
    powerWatts: Number(inputs.watts.value || 0),
    pricePerKwh: Number(inputs.price.value || 0),
    currency: inputs.currency.value.trim().toUpperCase(),
    fixedMonthly: Number(inputs.fixed.value || 0),
    fixedNote: inputs.note.value.trim(),
  });
  const estimate = () => {
    const c = read();
    const kwh = (c.powerWatts / 1000) * 730;
    $('cost-estimate').textContent = `≈ ${(kwh * c.pricePerKwh + c.fixedMonthly).toFixed(2)} ${c.currency} per month (${kwh.toFixed(0)} kWh)`;
  };
  form.addEventListener('input', () => {
    estimate();
    status.textContent = '';
  });
  estimate();

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    problems.hidden = true;
    const r = await fetch('/api/v1/settings/hosting-cost', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(read()),
    });
    const body = (await r.json().catch(() => ({}))) as { error?: string; problems?: string[] };
    if (!r.ok) {
      const list = body.problems?.length ? body.problems : [body.error ?? `Could not save (HTTP ${r.status})`];
      problems.replaceChildren(...list.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
      problems.hidden = false;
      return;
    }
    status.textContent = 'Saved.';
  });
}
