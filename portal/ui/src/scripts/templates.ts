// portal/ui/src/scripts/templates.ts — template and block library, plus the admin review queue.
import { fetchMe, type Operator } from '../lib/api';
import {
  CATEGORIES,
  FORMATS,
  STATUS_LABEL,
  bySlug,
  latestPublished,
  lifecycle,
  listBlocks,
  listTemplates,
  openVersion,
  type Block,
  type Status,
  type Template,
} from '../lib/catalog';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openTextModal } from '../lib/modal';
import { pill, type Tone } from '../lib/status';

let me: Operator | null = null;
let blocks: Block[] = [];
let templates: Template[] = [];

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const when = (iso: string) => new Date(iso).toLocaleDateString();
const isOperator = () => me?.role === 'operator' || me?.role === 'admin';
const isAdmin = () => me?.role === 'admin';

const STATUS_TONE: Record<Status, Tone> = { draft: 'neutral', in_review: 'warn', published: 'ok', deprecated: 'fail' };
const statusPill = (s: Status) => pill(STATUS_LABEL[s], STATUS_TONE[s]);
const categoryLabel = (c: string) => CATEGORIES.find((x) => x.value === c)?.label ?? c;
const formatLabel = (f: string) => FORMATS.find((x) => x.value === f)?.label ?? f;

function showError(message: string | null): void {
  const e = byId('library-error');
  e.hidden = !message;
  e.textContent = message ?? '';
}

function matches(text: string, query: string): boolean {
  return text.toLowerCase().includes(query.trim().toLowerCase());
}

// ---- Templates -----------------------------------------------------------------

const hiddenPill = (v: { hiddenAt?: string }) =>
  v.hiddenAt ? html` <span class="pill" title="Hidden from the library and pickers">hidden</span>` : '';

function templateRow(versions: Template[]): SafeHtml {
  const published = latestPublished(versions);
  const open = isOperator() ? openVersion(versions) : undefined;
  const shown = published ?? open ?? versions[0];
  const actions: SafeHtml[] = [];
  if (published) actions.push(html`<a class="btn-ceramic" href="/templates/use?id=${published.id}">Use</a>`);
  if (open) actions.push(html`<a class="btn-ceramic btn-subtle" href="/templates/edit?id=${open.id}">${open.status === 'draft' ? 'Edit draft' : 'View in review'}</a>`);
  else if (isOperator() && published) actions.push(html`<button type="button" class="btn-ceramic btn-subtle" data-new-version="template:${published.id}">New version</button>`);
  if (isAdmin() && published) actions.push(html`<a class="btn-ceramic btn-subtle" href="/templates/edit?id=${published.id}" title="Open this version: hide, unhide or delete it">Manage</a>`);
  return html`
    <tr>
      <td><strong>${shown.name}</strong><div class="muted meta">${shown.description || shown.slug}</div></td>
      <td>v${shown.version}${open && published ? html` <span class="muted meta">(v${open.version} ${STATUS_LABEL[open.status]})</span>` : ''}</td>
      <td>${statusPill(shown.status)}${hiddenPill(shown)}</td>
      <td class="muted">${when(shown.updatedAt)}</td>
      <td><div class="btn-row">${actions}</div></td>
    </tr>
  `;
}

function renderTemplates(): void {
  const query = byId<HTMLInputElement>('template-search').value;
  const groups = [...bySlug(templates).values()].filter((v) => matches(`${v[0].name} ${v[0].slug} ${v[0].description}`, query));
  setHtml(
    byId('templates-tbody'),
    groups.length === 0
      ? html`<tr><td colspan="5" class="muted">${templates.length === 0 ? (isOperator() ? 'No templates yet. Create the first one.' : 'No templates have been published yet.') : 'No templates match.'}</td></tr>`
      : groups.map(templateRow)
  );
}

// ---- Blocks ----------------------------------------------------------------------

function blockRow(versions: Block[]): SafeHtml {
  const published = latestPublished(versions);
  const open = isOperator() ? openVersion(versions) : undefined;
  const shown = open ?? published ?? versions[0];
  const actions: SafeHtml[] = [];
  if (isOperator()) {
    if (open) actions.push(html`<a class="btn-ceramic btn-subtle" href="/templates/blocks/edit?id=${open.id}">${open.status === 'draft' ? 'Edit draft' : 'View in review'}</a>`);
    else if (published) {
      actions.push(html`<a class="btn-ceramic btn-subtle" href="/templates/blocks/edit?id=${published.id}">View</a>`);
      actions.push(html`<button type="button" class="btn-ceramic btn-subtle" data-new-version="block:${published.id}">New version</button>`);
    }
  }
  return html`
    <tr>
      <td><strong>${shown.name}</strong><div class="muted meta"><code>${shown.slug}</code>${shown.description ? html` · ${shown.description}` : ''}</div></td>
      <td>${categoryLabel(shown.category)}</td>
      <td class="muted">${formatLabel(shown.format)}</td>
      <td>v${shown.version}</td>
      <td>${statusPill(shown.status)}${hiddenPill(shown)}</td>
      <td><div class="btn-row">${actions}</div></td>
    </tr>
  `;
}

function renderBlocks(): void {
  const query = byId<HTMLInputElement>('block-search').value;
  const category = byId<HTMLSelectElement>('block-category').value;
  const groups = [...bySlug(blocks).values()].filter(
    (v) => (!category || v[0].category === category) && matches(`${v[0].name} ${v[0].slug} ${v[0].description}`, query)
  );
  setHtml(
    byId('blocks-tbody'),
    groups.length === 0 ? html`<tr><td colspan="6" class="muted">No blocks match.</td></tr>` : groups.map(blockRow)
  );
}

// ---- Review queue (admins) ----------------------------------------------------------

function renderReview(): void {
  const section = byId('review-section');
  if (!isAdmin()) {
    section.hidden = true;
    return;
  }
  const waiting = [
    ...templates.filter((t) => t.status === 'in_review').map((t) => ({ kind: 'template' as const, item: t, edit: `/templates/edit?id=${t.id}#history` })),
    ...blocks.filter((b) => b.status === 'in_review').map((b) => ({ kind: 'block' as const, item: b, edit: `/templates/blocks/edit?id=${b.id}` })),
  ];
  section.hidden = waiting.length === 0;
  setHtml(
    byId('review-tbody'),
    waiting.map(
      ({ kind, item, edit }) => html`
        <tr>
          <td><strong>${item.name}</strong><div class="muted meta"><code>${item.slug}</code></div></td>
          <td>${kind}</td>
          <td>v${item.version}</td>
          <td>${item.createdBy}</td>
          <td class="muted">${when(item.updatedAt)}</td>
          <td>
            <div class="btn-row">
              <a class="btn-ceramic btn-subtle" href="${edit}">Review</a>
              <button type="button" class="btn-ceramic" data-publish="${kind}:${item.id}">Publish</button>
              <button type="button" class="btn-ceramic btn-subtle" data-request-changes="${kind}:${item.id}">Request changes</button>
            </div>
          </td>
        </tr>
      `
    )
  );
}

// ---- Actions ----------------------------------------------------------------------------

function parseTarget(value: string | undefined): { kind: 'block' | 'template'; id: string } | null {
  const [kind, id] = (value ?? '').split(':');
  return (kind === 'block' || kind === 'template') && id ? { kind, id } : null;
}

document.addEventListener('click', async (e) => {
  const target = (e.target as HTMLElement).closest<HTMLButtonElement>('button[data-new-version], button[data-publish], button[data-request-changes]');
  if (!target) return;
  showError(null);

  if (target.dataset.newVersion) {
    const t = parseTarget(target.dataset.newVersion);
    if (!t) return;
    const r = await lifecycle<{ id: string }>(t.kind, t.id, 'new-version');
    if (!r.ok) return showError(r.error);
    window.location.href = t.kind === 'block' ? `/templates/blocks/edit?id=${r.data.id}` : `/templates/edit?id=${r.data.id}`;
    return;
  }
  if (target.dataset.publish) {
    const t = parseTarget(target.dataset.publish);
    if (!t) return;
    const r = await lifecycle(t.kind, t.id, 'publish');
    if (!r.ok) return showError(r.error);
  }
  if (target.dataset.requestChanges) {
    const t = parseTarget(target.dataset.requestChanges);
    if (!t) return;
    const note = await openTextModal({
      title: 'Request changes',
      description: 'The version goes back to draft with your note.',
      label: 'What needs to change?',
      confirmLabel: 'Send back',
    });
    if (!note) return;
    const r = await lifecycle(t.kind, t.id, 'request-changes', note);
    if (!r.ok) return showError(r.error);
  }
  await load();
});

byId('template-search').addEventListener('input', renderTemplates);
byId('block-search').addEventListener('input', renderBlocks);
byId('block-category').addEventListener('change', renderBlocks);
byId('show-hidden').addEventListener('change', () => load());

async function load(): Promise<void> {
  try {
    me = me ?? (await fetchMe());
    const withHidden = isAdmin() && byId<HTMLInputElement>('show-hidden').checked;
    [blocks, templates] = await Promise.all([listBlocks(withHidden), listTemplates(withHidden)]);
  } catch (err) {
    showError(`Could not load the library: ${(err as Error).message}`);
    return;
  }
  byId('show-hidden-wrap').hidden = !isAdmin();
  byId('new-template-btn').hidden = !isOperator();
  byId('new-block-btn').hidden = !isOperator();
  renderReview();
  renderTemplates();
  renderBlocks();
}

load();
