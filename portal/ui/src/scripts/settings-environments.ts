// Settings → Environments: the list (order, names, colours), how watched
// containers are assigned, and moving data off an environment being removed.
import { fetchEnvironments, type Environment, type EnvironmentSettings } from '../lib/environments';
import { html, setHtml } from '../lib/html';
import { fetchWorkloads } from '../lib/workloads';

interface Row extends Environment {
  /** Saved before: its slug is permanent. */
  saved: boolean;
  /** For new rows: the slug was typed by hand, so stop deriving it from the name. */
  slugTouched?: boolean;
}

interface Usage {
  findings: number;
  fleetSnapshots: number;
  auditRuns: number;
}

const $ = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const PALETTE = ['#4f9cf0', '#e4ba6a', '#e0626b', '#34d399', '#a78bfa', '#f472b6', '#38bdf8', '#fb923c'];

let rows: Row[] = [];
let compose: { project: string; slug: string }[] = [];
let hostDefault = '';
let editable = false;
let savedNames = new Map<string, string>();

export const slugify = (name: string): string =>
  name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 32)
    .replace(/-+$/, '');

function load(settings: EnvironmentSettings): void {
  rows = settings.environments.map((e) => ({ ...e, saved: true }));
  compose = Object.entries(settings.composeProjects ?? {})
    .map(([project, slug]) => ({ project, slug }))
    .sort((a, b) => a.project.localeCompare(b.project));
  hostDefault = settings.hostDefault;
  savedNames = new Map(settings.environments.map((e) => [e.slug, e.name]));
}

const disabled = () => (editable ? '' : html`disabled`);

function envOptions(selected: string, allowNone: boolean) {
  return [
    allowNone ? html`<option value="" ${selected === '' ? html`selected` : ''}>None (only under All Envs)</option>` : '',
    rows
      .filter((r) => r.slug)
      .map((r) => html`<option value="${r.slug}" ${r.slug === selected ? html`selected` : ''}>${r.name || r.slug}</option>`),
  ];
}

function render(): void {
  setHtml(
    $('env-tbody'),
    rows.map(
      (r, i) => html`
        <tr data-row="${i}">
          <td><input type="color" value="${r.colour}" data-field="colour" aria-label="Colour for ${r.name || 'new environment'}" ${disabled()} /></td>
          <td><input type="text" value="${r.name}" data-field="name" maxlength="40" required aria-label="Name" ${disabled()} /></td>
          <td>
            ${r.saved
              ? html`<code title="Slugs are permanent once saved">${r.slug}</code>`
              : html`<input type="text" class="mono" value="${r.slug}" data-field="slug" maxlength="32" placeholder="e.g. qa" aria-label="Slug" />`}
          </td>
          <td>
            ${editable
              ? html`<div class="btn-row nowrap">
                  <button type="button" class="btn-ceramic btn-subtle" data-move="${i}:-1" aria-label="Move ${r.name} up" ${i === 0 ? html`disabled` : ''}>↑</button>
                  <button type="button" class="btn-ceramic btn-subtle" data-move="${i}:1" aria-label="Move ${r.name} down" ${i === rows.length - 1 ? html`disabled` : ''}>↓</button>
                  <button type="button" class="btn-ceramic btn-subtle btn-danger" data-remove="${i}" aria-label="Remove ${r.name}">Remove</button>
                </div>`
              : ''}
          </td>
        </tr>
      `
    )
  );
  setHtml($('env-host-default'), envOptions(hostDefault, true));
  ($('env-host-default') as HTMLSelectElement).disabled = !editable;
  setHtml(
    $('env-compose-tbody'),
    compose.length === 0
      ? html`<tr><td colspan="3" class="muted">No mappings: containers use their label or the host default.</td></tr>`
      : compose.map(
          (m, i) => html`
            <tr data-map="${i}">
              <td><input type="text" class="mono" list="env-compose-projects" value="${m.project}" data-map-field="project" aria-label="Compose project" ${disabled()} /></td>
              <td><select data-map-field="slug" aria-label="Environment for ${m.project}" ${disabled()}>${envOptions(m.slug, false)}</select></td>
              <td>${editable ? html`<button type="button" class="btn-ceramic btn-subtle btn-danger" data-unmap="${i}" aria-label="Remove mapping for ${m.project}">Remove</button>` : ''}</td>
            </tr>
          `
        )
  );
}

function setStatus(text: string): void {
  $('env-status').textContent = text;
}

function showProblems(list: string[]): void {
  const el = $<HTMLUListElement>('env-problems');
  el.hidden = list.length === 0;
  el.replaceChildren(...list.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
}

function describeUsage(u: Usage): string {
  const parts: [number, string][] = [
    [u.findings, 'finding'],
    [u.fleetSnapshots, 'fleet snapshot'],
    [u.auditRuns, 'audit run'],
  ];
  return parts
    .filter(([n]) => n > 0)
    .map(([n, what]) => `${n} ${what}${n === 1 ? '' : 's'}`)
    .join(', ');
}

/** Removed environments still in use: ask where their data goes, then save again. */
function askReassign(inUse: Record<string, Usage>): void {
  const box = $('env-reassign');
  const kept = rows.filter((r) => r.slug);
  setHtml(
    box,
    html`
      <p><strong>Some removed environments still have data.</strong> Choose where it moves; this happens when you save.</p>
      ${Object.entries(inUse).map(
        ([slug, usage]) => html`
          <label class="field reassign-row">
            <span>${savedNames.get(slug) ?? slug} (<code>${slug}</code>): ${describeUsage(usage)} → move to</span>
            <select data-reassign="${slug}">${kept.map((r) => html`<option value="${r.slug}">${r.name}</option>`)}</select>
          </label>
        `
      )}
      <div class="btn-row">
        <button type="button" class="btn-ceramic" id="env-reassign-save">Move and save</button>
        <button type="button" class="btn-ceramic btn-subtle" id="env-reassign-cancel">Cancel</button>
      </div>
    `
  );
  box.hidden = false;
  $('env-reassign-save').addEventListener('click', () => {
    const reassign: Record<string, string> = {};
    box.querySelectorAll<HTMLSelectElement>('[data-reassign]').forEach((s) => (reassign[s.dataset.reassign!] = s.value));
    save(reassign);
  });
  $('env-reassign-cancel').addEventListener('click', () => {
    box.hidden = true;
    setStatus('Not saved.');
  });
}

async function save(reassign?: Record<string, string>): Promise<void> {
  showProblems([]);
  $('env-reassign').hidden = true;
  setStatus('Saving…');
  const body = {
    environments: rows.map(({ slug, name, colour }) => ({ slug, name, colour })),
    composeProjects: Object.fromEntries(compose.filter((m) => m.project.trim()).map((m) => [m.project.trim(), m.slug])),
    hostDefault,
    reassign,
  };
  const res = await fetch('/api/v1/settings/environments', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (res.status === 409) {
    setStatus('');
    const conflict = data as { inUse?: Record<string, Usage>; rules?: Record<string, string[]> };
    if (conflict.rules) {
      // Rules live in the repository: they have to change before the environment can go.
      showProblems(
        Object.entries(conflict.rules).map(
          ([slug, ids]) => `${savedNames.get(slug) ?? slug} is still targeted by policy rule${ids.length === 1 ? '' : 's'} ${ids.join(', ')}. Change ${ids.length === 1 ? 'it' : 'them'} in the Policy Studio first.`
        )
      );
      return;
    }
    askReassign(conflict.inUse ?? {});
    return;
  }
  if (!res.ok) {
    setStatus('');
    const d = data as { error?: string; problems?: string[] };
    showProblems(d.problems?.length ? d.problems : [d.error ?? `Could not save (HTTP ${res.status})`]);
    return;
  }
  load(data as EnvironmentSettings);
  render();
  setStatus('Saved.');
  window.dispatchEvent(new CustomEvent('kintsugi:environments-changed'));
}

function bind(): void {
  const tbody = $('env-tbody');
  tbody.addEventListener('input', (e) => {
    const input = e.target as HTMLInputElement;
    const row = rows[Number(input.closest<HTMLElement>('[data-row]')?.dataset.row)];
    const field = input.dataset.field as 'colour' | 'name' | 'slug' | undefined;
    if (!row || !field) return;
    row[field] = input.value;
    if (field === 'slug') row.slugTouched = true;
    if (field === 'name' && !row.saved && !row.slugTouched) {
      row.slug = slugify(input.value);
      const slugInput = input.closest('tr')!.querySelector<HTMLInputElement>('[data-field="slug"]');
      if (slugInput) slugInput.value = row.slug;
    }
    setStatus('Unsaved changes.');
  });
  // Names feed the environment dropdowns; refresh them once a name is committed.
  tbody.addEventListener('change', () => render());
  tbody.addEventListener('click', (e) => {
    const btn = (e.target as HTMLElement).closest<HTMLButtonElement>('button');
    if (!btn) return;
    if (btn.dataset.move) {
      const [i, d] = btn.dataset.move.split(':').map(Number);
      [rows[i], rows[i + d]] = [rows[i + d], rows[i]];
    } else if (btn.dataset.remove) {
      const [removed] = rows.splice(Number(btn.dataset.remove), 1);
      if (hostDefault === removed.slug) hostDefault = '';
      compose = compose.filter((m) => m.slug !== removed.slug);
    } else return;
    setStatus('Unsaved changes.');
    render();
  });
  $('env-add').addEventListener('click', () => {
    rows.push({ slug: '', name: '', colour: PALETTE[rows.length % PALETTE.length], saved: false });
    render();
    $('env-tbody').querySelector<HTMLInputElement>('tr:last-child [data-field="name"]')?.focus();
  });
  $('env-host-default').addEventListener('change', (e) => {
    hostDefault = (e.target as HTMLSelectElement).value;
    setStatus('Unsaved changes.');
  });

  const ctbody = $('env-compose-tbody');
  const onMap = (e: Event) => {
    const el = e.target as HTMLInputElement | HTMLSelectElement;
    const m = compose[Number(el.closest<HTMLElement>('[data-map]')?.dataset.map)];
    const field = el.dataset.mapField as 'project' | 'slug' | undefined;
    if (!m || !field) return;
    m[field] = el.value;
    setStatus('Unsaved changes.');
  };
  ctbody.addEventListener('input', onMap);
  ctbody.addEventListener('change', onMap);
  ctbody.addEventListener('click', (e) => {
    const i = (e.target as HTMLElement).closest<HTMLButtonElement>('[data-unmap]')?.dataset.unmap;
    if (i === undefined) return;
    compose.splice(Number(i), 1);
    setStatus('Unsaved changes.');
    render();
  });
  $('env-compose-add').addEventListener('click', () => {
    compose.push({ project: '', slug: rows[0]?.slug ?? '' });
    render();
    $('env-compose-tbody').querySelector<HTMLInputElement>('tr:last-child [data-map-field="project"]')?.focus();
  });

  $('env-form').addEventListener('submit', (e) => {
    e.preventDefault();
    save();
  });
}

export async function initEnvironmentsTab(isAdmin: boolean): Promise<void> {
  editable = isAdmin;
  const settings = await fetchEnvironments();
  if (!settings) {
    showProblems(['Could not load the environments.']);
    return;
  }
  load(settings);
  bind();
  render();

  // Suggest Compose projects that have watched containers.
  const report = await fetchWorkloads().catch(() => null);
  const projects = [...new Set([...(report?.workloads ?? []), ...(report?.peers ?? [])].map((w) => w.group).filter(Boolean))].sort();
  setHtml($('env-compose-projects'), projects.map((p) => html`<option value="${p}"></option>`));
}
