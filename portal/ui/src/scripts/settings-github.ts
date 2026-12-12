// Settings → GitHub: the sync interval, as a slider that shows what it costs
// against each token's GitHub rate limit.
import { INTERVAL_STOPS, intervalLabel, nearestStop, shortestSafeStop, sourceUse, type GitHubBudget, type GitHubSyncSettings } from '../lib/github-sync';
import { html, setHtml } from '../lib/html';

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const fmt = (n: number) => Math.round(n).toLocaleString();
const repos = (n: number) => `${n} repositor${n === 1 ? 'y' : 'ies'}`;

/** What the estimate rests on, for the line under each bar. */
function basis(b: GitHubBudget) {
  const measured =
    b.measured === b.repositories
      ? `averaged over ${repos(b.repositories)}`
      : b.measured === 0
        ? `${repos(b.repositories)}, not synced yet: a guess`
        : `${b.measured} of ${repos(b.repositories)} measured, the rest assumed alike`;
  if (!b.firstSyncsOnly) return measured;
  const which = b.firstSyncsOnly === b.measured ? 'only first syncs so far' : `${b.firstSyncsOnly} only had their first sync`;
  return html`${measured} · <strong>${which}</strong>, which read everything: expect much less once they've synced again`;
}

export async function initGitHubTab(isAdmin: boolean): Promise<void> {
  const form = $<HTMLFormElement>('github-form');
  const slider = $<HTMLInputElement>('github-interval');
  const estimate = $('github-estimate');
  const problems = $<HTMLUListElement>('github-problems');
  const status = $('github-status');
  slider.max = String(INTERVAL_STOPS.length - 1);
  slider.disabled = !isAdmin;

  let settings: GitHubSyncSettings;
  const load = async (): Promise<boolean> => {
    const res = await fetch('/api/v1/settings/github-sync');
    if (!res.ok) {
      setHtml(estimate, html`<p class="form-error">Could not load the GitHub settings (HTTP ${res.status}).</p>`);
      return false;
    }
    settings = (await res.json()) as GitHubSyncSettings;
    $('github-off').hidden = settings.enabled;
    slider.value = String(nearestStop(settings.intervalMinutes));
    return true;
  };

  const render = () => {
    const minutes = INTERVAL_STOPS[Number(slider.value)];
    $('github-interval-label').textContent = intervalLabel(minutes);
    $('github-interval-origin').textContent =
      minutes !== settings.intervalMinutes && Number(slider.value) !== nearestStop(settings.intervalMinutes)
        ? `(not saved; now ${intervalLabel(settings.intervalMinutes).toLowerCase()})`
        : settings.fromSetting
          ? '(set here)'
          : `(GITHUB_SYNC_INTERVAL${INTERVAL_STOPS.includes(settings.intervalMinutes) ? '' : `: ${settings.intervalMinutes} min, shown as the nearest step`})`;
    slider.setAttribute('aria-valuetext', intervalLabel(minutes));
    if (!settings.sources.length) {
      setHtml(estimate, html`<p class="muted meta">No sources configured, so nothing to estimate.</p>`);
      return;
    }
    const rows = settings.sources.map((b) => {
      const u = sourceUse(b, minutes, settings.reserve);
      const pct = Math.round(u.share * 100);
      const limit = b.rateLimitSeen ? `${fmt(b.rateLimit)} an hour` : `${fmt(b.rateLimit)} an hour (assumed until GitHub answers)`;
      const note = u.level === 'over' ? ' · over the limit' : u.level === 'warn' ? ' · leaves little for other tools on this account' : '';
      return html`<div class="rate-source">
        <span><strong>${b.source}</strong>: ≈ ${fmt(u.perHour)} of ${fmt(u.usable)} usable requests an hour (${pct}%)${note}</span>
        <div class="rate-bar ${u.level === 'ok' ? '' : u.level}" role="img" aria-label="${pct}% of the usable limit">
          <span style="width: ${Math.min(100, u.share * 100).toFixed(1)}%"></span>
        </div>
        <span class="muted meta">Limit ${limit}, ${fmt(settings.reserve)} kept for syncs people ask for · ${basis(b)} · if every answer changed: ≈ ${fmt(u.worstPerHour)} an hour</span>
      </div>`;
    });
    const safe = shortestSafeStop(settings);
    setHtml(estimate, [
      ...rows,
      html`<p class="muted meta">Shortest interval within the limit: ${safe ? intervalLabel(safe).toLowerCase() : 'none'}. Tokens of one GitHub account share its limit, along with that account's other tools.</p>`,
    ]);
  };

  if (!(await load())) return;
  render();
  slider.addEventListener('input', () => {
    status.textContent = '';
    problems.hidden = true;
    render();
  });

  const save = async (intervalMinutes: number | null) => {
    problems.hidden = true;
    const r = await fetch('/api/v1/settings/github-sync', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ intervalMinutes }),
    });
    const body = (await r.json().catch(() => ({}))) as { error?: string };
    if (!r.ok) {
      problems.replaceChildren(Object.assign(document.createElement('li'), { textContent: body.error ?? `Could not save (HTTP ${r.status})` }));
      problems.hidden = false;
      return;
    }
    await load();
    render();
    status.textContent = 'Saved.';
  };
  form.addEventListener('submit', (e) => {
    e.preventDefault();
    void save(INTERVAL_STOPS[Number(slider.value)]);
  });
  $('github-reset').addEventListener('click', () => void save(null));
}
