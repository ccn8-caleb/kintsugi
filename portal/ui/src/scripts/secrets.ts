// portal/ui/src/scripts/secrets.ts — Configs & Secrets inventory: repository
// declarations, container runtime and secret store metadata, cross-referenced.
import { showCommandDrawer } from '../lib/drawer';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openInfoModal } from '../lib/modal';
import { pill, type Tone } from '../lib/status';
import { buildVscodeFileUri } from '../lib/vscode';

interface Source {
  layer: 'declared' | 'runtime' | 'store';
  origin: string;
  file?: string;
  line?: number;
  scope?: string;
  ref?: string;
  detail?: string;
  value?: string;
  literal?: boolean;
}

interface StoreEntry {
  path: string;
  type: string;
  version: number;
  lastModified: string;
  modifiedBy?: string;
  description?: string;
  metadata?: Record<string, string>;
}

type Finding = 'hardcoded' | 'missing-in-store' | 'not-in-runtime' | 'rotation-due' | 'not-declared';

interface Item {
  id: string;
  name: string;
  kind: 'secret' | 'config';
  declared: Source[];
  runtime: Source[];
  store: StoreEntry[];
  value?: string;
  findings: Finding[];
  rotateCommand?: string;
  placement: 'store' | 'environment' | 'shared' | 'git';
  placementReason: string;
}

interface Inventory {
  items: Item[];
  store: { backend: string; location: string; state: 'off' | 'ok' | 'error'; message?: string; entries: number };
  maxAgeDays: number;
  counts: Record<string, number>;
  warnings: string[];
  repoFiles: number;
  containers: number;
  generatedAt: string;
}

const FINDINGS: Record<Finding, { label: string; tone: Tone; explain: (inv: Inventory) => string }> = {
  hardcoded: { label: 'Hard-coded', tone: 'fail', explain: () => 'A value is written into the repository. Move it to the store or an untracked env file.' },
  'missing-in-store': { label: 'Missing in store', tone: 'fail', explain: () => 'Declared in the repository, but the secret store has no matching entry.' },
  'not-in-runtime': { label: 'Not in runtime', tone: 'warn', explain: () => 'Its Compose service is running without this variable or secret file.' },
  'rotation-due': { label: 'Rotation due', tone: 'warn', explain: (inv) => `Unchanged in the store for more than ${inv.maxAgeDays} days.` },
  'not-declared': { label: 'Not declared', tone: 'neutral', explain: () => 'In the store, but nothing in the repository refers to it.' },
};

const PLACE_LABEL: Record<Item['placement'], string> = {
  store: 'in the secret store',
  environment: 'per environment',
  shared: 'in one shared definition',
  git: 'in Git',
};

// Config groups, in display order (docs/config-placement.md).
const CONFIG_GROUPS: { key: Item['placement']; title: string; why: string; empty: string }[] = [
  {
    key: 'environment',
    title: 'Per environment',
    why: 'Addresses and identities that change between deployments (URLs, issuers, OAuth client IDs). Keep one set per environment: an overlay in Git (Kustomize, compose.<env>.yaml) or parameters under /<app>/<env>/ in the store.',
    empty: 'None.',
  },
  {
    key: 'shared',
    title: 'Shared across projects',
    why: 'Declared by more than one project under the same name. Define it once so the projects cannot drift apart.',
    empty: 'None under the same name. The same value under different names is not detected: for example GRAFANA_URL (portal) and GRAFANA_ROOT_URL (monitoring) both hold Grafana’s address.',
  },
  {
    key: 'git',
    title: 'Keep in Git',
    why: 'Settings of one service that rarely change (ports, switches, retention), and wiring built from other variables. They belong next to the code that reads them, reviewed and versioned with it.',
    empty: 'None.',
  },
];

const BACKEND: Record<string, string> = { 'aws-ssm': 'AWS SSM Parameter Store', openbao: 'OpenBao' };

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
let inv: Inventory | null = null;
let filter: 'all' | 'attention' | Finding = 'all';

const muted = (t: string) => html`<span class="muted">${t}</span>`;

function age(iso: string): string {
  const days = Math.floor((Date.now() - new Date(iso).getTime()) / 86_400_000);
  if (Number.isNaN(days)) return '';
  if (days < 1) return 'today';
  if (days < 60) return `${days} d ago`;
  return `${Math.round(days / 30)} mo ago`;
}

function where(s: Source): string {
  return s.file ? `${s.file}${s.line ? `:${s.line}` : ''}` : s.scope ?? s.origin;
}

function declaredCell(it: Item): SafeHtml {
  if (it.declared.length === 0) return muted('—');
  const first = it.declared[0];
  const more = it.declared.length - 1;
  return html`<code class="break-all">${where(first)}</code>${more > 0 ? html` <span class="muted meta">+${more}</span>` : ''}`;
}

function storeCell(it: Item): SafeHtml {
  if (it.store.length === 0) return muted(inv?.store.state === 'ok' ? 'not in store' : '—');
  const e = it.store[0];
  return html`<code class="break-all">${e.path}</code><div class="muted meta">v${e.version} · ${age(e.lastModified)}${it.store.length > 1 ? ` · +${it.store.length - 1}` : ''}</div>`;
}

function runtimeCell(it: Item): SafeHtml {
  if (it.runtime.length === 0) return muted('—');
  const names = [...new Set(it.runtime.map((r) => r.scope))];
  return html`${names.slice(0, 2).join(', ')}${names.length > 2 ? html` <span class="muted meta">+${names.length - 2}</span>` : ''}`;
}

function findingPills(it: Item): SafeHtml {
  if (it.findings.length === 0) return pill('OK', 'ok');
  return html`${it.findings.map((f) => html`<span title="${FINDINGS[f].explain(inv!)}">${pill(FINDINGS[f].label, FINDINGS[f].tone)}</span> `)}`;
}

function actions(it: Item): SafeHtml {
  return html`<div class="btn-row nowrap">
    <button type="button" class="btn-ceramic btn-subtle" data-details="${it.id}">Details</button>
    ${it.rotateCommand ? html`<button type="button" class="btn-ceramic btn-subtle" data-rotate="${it.id}">Rotate…</button>` : ''}
  </div>`;
}

function matches(it: Item, q: string): boolean {
  if (filter === 'attention' && it.findings.length === 0) return false;
  if (filter !== 'all' && filter !== 'attention' && !it.findings.includes(filter)) return false;
  if (!q) return true;
  const hay = [it.name, ...it.declared.map(where), ...it.runtime.map((r) => r.scope ?? ''), ...it.store.map((e) => e.path)].join(' ').toLowerCase();
  return hay.includes(q);
}

function render(): void {
  if (!inv) return;
  const d = inv;
  const st = d.store;
  setHtml(
    $('secrets-store'),
    st.state === 'off'
      ? html`${pill('no store', 'neutral')} <span class="muted">Repository and runtime only. Set <code>SECRETS_BACKEND</code> (aws-ssm or openbao) to add store metadata.</span>`
      : st.state === 'error'
        ? html`${pill(`${BACKEND[st.backend] ?? st.backend}: unreachable`, 'fail')} <span class="muted">${st.message}</span>`
        : html`${pill(BACKEND[st.backend] ?? st.backend, 'ok')} <code>${st.location}</code> <span class="muted meta">· ${st.entries} entries · ${d.repoFiles} repository files · ${d.containers} watched containers</span>`
  );

  const counted = (Object.keys(FINDINGS) as Finding[]).filter((f) => (d.counts[f] ?? 0) > 0);
  const attention = d.items.filter((i) => i.findings.length > 0).length;
  const btn = (key: typeof filter, label: string) =>
    html`<button type="button" class="btn-ceramic ${filter === key ? '' : 'btn-subtle'}" data-filter="${key}" aria-pressed="${String(filter === key)}">${label}</button>`;
  setHtml($('secrets-filters'), [
    btn('all', `All ${d.items.length}`),
    btn('attention', `Needs attention ${attention}`),
    ...counted.map((f) => btn(f, `${FINDINGS[f].label} ${d.counts[f]}`)),
  ]);

  const warn = $('secrets-warnings');
  warn.hidden = d.warnings.length === 0;
  warn.querySelector('summary')!.textContent = `${d.warnings.length} note${d.warnings.length === 1 ? '' : 's'} from the scan`;
  setHtml(warn.querySelector('ul')!, d.warnings.map((w) => html`<li>${w}</li>`));

  const q = $<HTMLInputElement>('secrets-search').value.trim().toLowerCase();
  const shown = d.items.filter((it) => matches(it, q));
  const secrets = shown.filter((it) => it.kind === 'secret');
  const configs = shown.filter((it) => it.kind === 'config');
  $('secrets-count').textContent = `${secrets.length} of ${d.counts.secret ?? 0}`;
  $('configs-count').textContent = `${configs.length} of ${d.counts.config ?? 0}`;
  const empty = (cols: number) => html`<tr><td colspan="${cols}" class="muted">Nothing matches.</td></tr>`;
  setHtml(
    $('secrets-tbody'),
    secrets.length === 0
      ? empty(6)
      : secrets.map(
          (it) => html`<tr>
            <td><button type="button" class="link-button" data-details="${it.id}">${it.name}</button></td>
            <td>${declaredCell(it)}</td>
            <td>${storeCell(it)}</td>
            <td>${runtimeCell(it)}</td>
            <td>${findingPills(it)}</td>
            <td>${actions(it)}</td>
          </tr>`
        )
  );
  const configRow = (it: Item) => html`<tr>
    <td><button type="button" class="link-button" data-details="${it.id}">${it.name}</button>${it.findings.length ? html`<div>${findingPills(it)}</div>` : ''}</td>
    <td>${it.value ? html`<code class="break-all">${it.value}</code>` : muted('—')}</td>
    <td>${declaredCell(it)}</td>
    <td>${storeCell(it)}</td>
    <td>${runtimeCell(it)}</td>
    <td>${actions(it)}</td>
  </tr>`;
  setHtml(
    $('configs-groups'),
    CONFIG_GROUPS.map((g) => {
      const rows = configs.filter((it) => it.placement === g.key);
      const total = d.items.filter((it) => it.kind === 'config' && it.placement === g.key).length;
      return html`
        <section class="config-group" data-group="${g.key}" aria-label="${g.title}">
          <h4 class="config-group-head">${g.title} <span class="muted meta">${total}</span></h4>
          <p class="muted meta config-group-why">${g.why}</p>
          ${total === 0
            ? html`<p class="muted config-group-empty">${g.empty}</p>`
            : html`<div class="table-wrap"><table>
                <thead><tr><th>Name</th><th>Value</th><th>Declared in</th><th>Store</th><th>Runtime</th><th>Actions</th></tr></thead>
                <tbody>${rows.length ? rows.map(configRow) : empty(6)}</tbody>
              </table></div>`}
        </section>
      `;
    })
  );
}

function details(it: Item): void {
  const d = inv!;
  const sourceRow = (s: Source) => html`<li>
    ${s.file ? html`<a href="${buildVscodeFileUri(s.file)}"><code>${where(s)}</code></a>` : html`<code>${where(s)}</code>`}
    <span class="muted meta">${s.origin}${s.scope && s.file ? ` · ${s.scope}` : ''}${s.detail ? ` · ${s.detail}` : ''}${s.ref ? ` · store path ${s.ref}` : ''}${s.literal && it.kind === 'secret' ? ' · value written here' : ''}</span>
    ${s.value && it.kind === 'config' ? html` <code>${s.value}</code>` : ''}
  </li>`;
  const body = html`
    <div class="detail-head">${pill(it.kind, it.kind === 'secret' ? 'warn' : 'neutral')} ${findingPills(it)}</div>
    <p class="muted">Should live: <strong>${PLACE_LABEL[it.placement]}</strong>, ${it.placementReason}.</p>
    ${it.findings.map((f) => html`<p class="notice-info">${FINDINGS[f].label}: ${FINDINGS[f].explain(d)}</p>`)}
    <section class="detail-section"><h4>Declared in the repository (${it.declared.length})</h4>
      ${it.declared.length ? html`<ul class="source-list">${it.declared.map(sourceRow)}</ul>` : html`<p class="muted">Nowhere.</p>`}</section>
    <section class="detail-section"><h4>Runtime (${it.runtime.length})</h4>
      ${it.runtime.length ? html`<ul class="source-list">${it.runtime.map((r) => html`<li><strong>${r.scope}</strong> <span class="muted meta">${r.origin === 'docker-secret' ? r.detail : 'environment variable'}${r.origin !== 'docker-secret' && r.detail ? ` · ${r.detail}` : ''}</span></li>`)}</ul>` : html`<p class="muted">No watched container uses it.</p>`}</section>
    <section class="detail-section"><h4>Secret store (${it.store.length})</h4>
      ${it.store.length
        ? it.store.map((e) => html`<dl class="kv">
            <dt>Path</dt><dd><code>${e.path}</code></dd>
            <dt>Type</dt><dd>${e.type}</dd>
            <dt>Version</dt><dd>${e.version}</dd>
            <dt>Last changed</dt><dd>${new Date(e.lastModified).toLocaleString()} (${age(e.lastModified)})${e.modifiedBy ? html` <span class="muted meta">by ${e.modifiedBy}</span>` : ''}</dd>
            ${e.description ? html`<dt>Description</dt><dd>${e.description}</dd>` : ''}
            ${e.metadata && Object.keys(e.metadata).length ? html`<dt>Metadata</dt><dd>${Object.entries(e.metadata).map(([k, v]) => html`<code>${k}=${v}</code> `)}</dd>` : ''}
          </dl>`)
        : html`<p class="muted">${d.store.state === 'ok' ? 'Not in the store.' : 'No store configured.'}</p>`}
    </section>
  `;
  openInfoModal({ title: it.name, description: 'Metadata only: secret values are never read or shown.', body });
}

function rotate(it: Item): void {
  if (!it.rotateCommand || !inv) return;
  showCommandDrawer({
    title: `Rotate ${it.name}`,
    detail: `Sets a new value in ${BACKEND[inv.store.backend] ?? inv.store.backend} for ${it.store[0].path}. The command asks for the value in your terminal; it is never part of the command or sent to the portal.`,
    command: it.rotateCommand,
  });
}

async function load(refresh = false): Promise<void> {
  const res = await fetch(`/api/v1/secrets${refresh ? '?refresh=1' : ''}`);
  if (res.status === 401) {
    window.location.href = '/login';
    return;
  }
  if (!res.ok) {
    setHtml($('secrets-store'), html`<span class="form-error">Could not load the inventory (HTTP ${res.status}).</span>`);
    return;
  }
  inv = (await res.json()) as Inventory;
  render();
}

document.addEventListener('click', (e) => {
  const el = (e.target as Element).closest<HTMLElement>('[data-details], [data-rotate], [data-filter]');
  if (!el || !inv) return;
  if (el.dataset.filter) {
    filter = el.dataset.filter as typeof filter;
    render();
    return;
  }
  const it = inv.items.find((x) => x.id === (el.dataset.details ?? el.dataset.rotate));
  if (!it) return;
  if (el.dataset.rotate) rotate(it);
  else details(it);
});
$('secrets-search').addEventListener('input', render);
$('secrets-refresh').addEventListener('click', () => load(true));
load();
