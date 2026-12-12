// portal/ui/src/scripts/composer.ts — the template builder: one page with a tab
// each for the template (files and blocks), its inputs, its output and its history.
import { fetchMe, type Operator } from '../lib/api';
import { bindVersionAdmin, syncVersionAdmin } from '../lib/catalog-admin';
import {
  CATEGORIES,
  FORMATS,
  STATUS_LABEL,
  bySlug,
  getBlock,
  getTemplate,
  idFromURL,
  latestPublished,
  lifecycle,
  listBlocks,
  listTemplates,
  preview,
  saveTemplate,
  type Block,
  type Composition,
  type Format,
  type Instance,
  type PreviewResult,
  type Problem,
  type Schema,
  type Template,
} from '../lib/catalog';
import { createDiff, createEditor, createPlainEditor, type DiffView, type Editor } from '../lib/editor';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openConfirmModal, openTextModal } from '../lib/modal';
import { renderParamsForm, renderSchemaEditor } from '../lib/params';
import { createPreviewPane, debounce } from '../lib/preview';
import { pill } from '../lib/status';
import { bindTabs } from '../lib/tabs';
import { describeTemplate, joinFiles, previousVersion, type Definition } from '../lib/template-history';

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

let me: Operator | null = null;
let template: Template | null = null;
let blocks: Block[] = [];
let blocksById = new Map<string, Block>();
let schema: Schema = { properties: {}, required: [] };
let examples: Record<string, unknown> = {};
let composition: Composition = { files: [] };
let selected: { file: number; inst: number } | null = null;
let problems: Problem[] = [];
let dirty = false;
/** Counts edits, so one typed while a save is running stays unsaved. */
let edits = 0;
let overrideEditor: Editor | null = null;

// Same width as the stylesheet: below it the palette is opened by "Add block".
const narrow = window.matchMedia('(max-width: 1100px)');
const wide = window.matchMedia('(min-width: 1281px)');
const touch = window.matchMedia('(pointer: coarse)');
const editable = () => !template || template.status === 'draft';
const family = (f: string) => (f === 'hcl' ? 'hcl' : 'yaml');
const extFor = (f: Format) => (f === 'hcl' ? 'tf' : f === 'json' ? 'json' : 'yaml');

// ---- Palette -----------------------------------------------------------------------

/** Blocks offered in the palette: the newest published version per slug, plus open drafts. */
function paletteBlocks(): Block[] {
  const out: Block[] = [];
  for (const versions of bySlug(blocks).values()) {
    const published = latestPublished(versions);
    if (published) out.push(published);
    const draft = versions.find((v) => v.status === 'draft' || v.status === 'in_review');
    if (draft) out.push(draft);
  }
  return out;
}

function renderPalette(): void {
  const query = $<HTMLInputElement>('palette-search').value.trim().toLowerCase();
  const items = paletteBlocks().filter((b) => `${b.name} ${b.slug} ${b.description}`.toLowerCase().includes(query));
  setHtml(
    $('palette'),
    CATEGORIES.map(({ value, label }) => {
      const inCategory = items.filter((b) => b.category === value);
      if (inCategory.length === 0) return '';
      return html`
        <div class="palette-group">
          <div class="palette-heading">${label}</div>
          ${inCategory.map(
            (b) => html`
              <div class="palette-item" draggable="${String(editable())}" data-block="${b.id}" title="${b.slug} v${b.version}${b.description ? ` — ${b.description}` : ''}">
                <span class="palette-grip" aria-hidden="true">⠿</span>
                <span class="grow">${b.name}${b.status !== 'published' ? html` ${pill(STATUS_LABEL[b.status], 'neutral')}` : ''}</span>
                <button type="button" class="btn-ceramic btn-subtle palette-add" data-add-block="${b.id}" aria-label="Add ${b.name}" ${editable() ? '' : html`disabled`}>+</button>
              </div>
            `
          )}
        </div>
      `;
    })
  );
}

/** Where the palette's next block goes: a file, a new one, or (null) the selected file. */
let addTarget: number | 'new' | null = null;
const paletteDialog = $<HTMLDialogElement>('palette-dialog');

function setAddTarget(target: number | 'new' | null): void {
  addTarget = target;
  const label = $('palette-target');
  label.hidden = target === null;
  label.textContent = target === 'new' ? 'Choose a block to start a new file.' : target === null ? '' : `Choose a block for ${composition.files[target].path}.`;
}

function openPalette(target: number | 'new'): void {
  setAddTarget(target);
  if (narrow.matches) {
    paletteDialog.showModal();
    // Not the search box on a touch screen: the keyboard would cover the list.
    if (touch.matches) $('palette-close').focus();
  }
  else $('palette-search').focus();
}

/** A column beside the files on a wide screen, a sheet over the page on a narrow one. */
function layoutPalette(): void {
  if (paletteDialog.open) paletteDialog.close();
  // Not show(): it would move the focus here.
  paletteDialog.toggleAttribute('open', !narrow.matches);
}

// ---- Files ------------------------------------------------------------------------------

function problemsFor(file: number, inst: number): Problem[] {
  const path = composition.files[file]?.path;
  return problems.filter((p) => p.instance === inst && (p.file === path || renderedPathMatches(p.file, file)));
}

/** Problems carry the rendered path; match by position when the path has parameters. */
function renderedPathMatches(problemFile: string | undefined, fileIndex: number): boolean {
  if (!problemFile) return false;
  const pattern = composition.files[fileIndex].path.split(/\{\{%.*?%\}\}/).map((s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  return new RegExp(`^${pattern.join('.+')}$`).test(problemFile);
}

function instanceRow(fileIndex: number, i: number, inst: Instance): SafeHtml {
  const b = blocksById.get(inst.block);
  const isSelected = selected?.file === fileIndex && selected.inst === i;
  const failed = problemsFor(fileIndex, i).length > 0;
  return html`
    <li class="instance ${isSelected ? 'selected' : ''} ${failed ? 'has-problem' : ''}" data-select="${fileIndex}:${i}" tabindex="0" aria-expanded="${String(isSelected)}">
      <span class="grow">
        <span class="problem-dot" title="Has problems" ${failed ? '' : html`hidden`}>●</span>
        <strong>${b?.name ?? 'Unknown block'}</strong>
        <span class="muted meta">v${b?.version ?? '?'}${inst.override !== undefined ? ' · text overridden' : ''}</span>
      </span>
      ${editable()
        ? html`
          <button type="button" class="btn-ceramic btn-subtle" data-move="${fileIndex}:${i}:-1" aria-label="Move up" ${i === 0 ? html`disabled` : ''}>↑</button>
          <button type="button" class="btn-ceramic btn-subtle" data-move="${fileIndex}:${i}:1" aria-label="Move down" ${i === composition.files[fileIndex].blocks.length - 1 ? html`disabled` : ''}>↓</button>
          <button type="button" class="btn-ceramic btn-subtle" data-remove-inst="${fileIndex}:${i}" aria-label="Remove">✕</button>`
        : ''}
    </li>
    ${isSelected ? html`<li class="instance-settings" id="settings-slot"></li>` : ''}
  `;
}

function renderFiles(): void {
  // The settings hold an editor, so they're moved, not redrawn.
  const settings = $('block-settings');
  $('settings-home').append(settings);
  const formats = FORMATS.map((f) => html`<option value="${f.value}">${f.label}</option>`);
  setHtml(
    $('files'),
    composition.files.length === 0
      ? html`<p class="muted">No files yet. Start one with a block.</p>`
      : composition.files.map(
          (f, fi) => html`
            <div class="file-card drop-zone" data-drop="${fi}">
              <div class="inline-row file-card-head">
                <input class="mono grow" data-file-path="${fi}" value="${f.path}" aria-label="File path" spellcheck="false" />
                <select data-file-format="${fi}" aria-label="File format">${formats}</select>
                ${editable() ? html`<button type="button" class="btn-ceramic btn-subtle" data-remove-file="${fi}" aria-label="Remove file">✕</button>` : ''}
              </div>
              <ol class="instance-list">${f.blocks.map((inst, i) => instanceRow(fi, i, inst))}</ol>
              ${editable() ? html`<button type="button" class="btn-ceramic btn-subtle add-block" data-add-to="${fi}">+ Add block</button>` : ''}
            </div>
          `
        )
  );
  composition.files.forEach((f, fi) => {
    $('files').querySelector<HTMLSelectElement>(`select[data-file-format="${fi}"]`)!.value = f.format;
  });
  $('files').querySelectorAll<HTMLInputElement | HTMLSelectElement>('input, select').forEach((el) => (el.disabled = !editable()));
  document.getElementById('settings-slot')?.append(settings);
}

function addBlock(blockId: string, target: number | 'new' | 'selected'): void {
  const b = blocksById.get(blockId);
  if (!b || !editable()) return;
  let fi = target === 'selected' ? (selected?.file ?? (composition.files.length ? composition.files.length - 1 : 'new')) : target;
  if (fi === 'new') {
    composition.files.push({ path: `{{% .app %}}/${b.slug}.${extFor(b.format)}`, format: b.format, blocks: [] });
    fi = composition.files.length - 1;
  }
  const file = composition.files[fi];
  if (family(file.format) !== family(b.format)) {
    if (narrow.matches && paletteDialog.open) paletteDialog.close();
    refuse(`${b.name} is ${b.format}; it can't go into a ${file.format} file.`);
    return;
  }
  showErrors(null);
  file.blocks.push({ block: b.id });
  selected = { file: fi, inst: file.blocks.length - 1 };
  setAddTarget(null);
  if (narrow.matches && paletteDialog.open) paletteDialog.close();
  structureChanged();
  if (narrow.matches) $('files').querySelector('.instance.selected')?.scrollIntoView({ block: 'start', behavior: 'smooth' });
}

// ---- Inspector -----------------------------------------------------------------------------

function newerVersion(b: Block): Block | undefined {
  const published = latestPublished(bySlug(blocks).get(b.slug) ?? []);
  return published && published.version > b.version ? published : undefined;
}

function renderInspector(): void {
  const container = $('inspector');
  const inst = selected ? composition.files[selected.file]?.blocks[selected.inst] : undefined;
  const b = inst ? blocksById.get(inst.block) : undefined;
  $('override-pane').hidden = true;
  if (!selected || !inst || !b) {
    container.replaceChildren();
    return;
  }
  const params = Object.entries(b.parametersSchema.properties ?? {});
  const required = new Set(b.parametersSchema.required ?? []);
  const templateParams = Object.keys(schema.properties ?? {});
  const newer = newerVersion(b);
  const isMerge = b.placement.mode === 'merge';
  const isInto = b.placement.mode === 'into';
  const ownProblems = problemsFor(selected.file, selected.inst);

  setHtml(
    container,
    html`
      <p class="muted meta"><code>${b.slug}</code>${b.description ? html` · ${b.description}` : ''}</p>
      ${newer ? html`<p class="notice-info">Version ${newer.version} is published. <button type="button" class="btn-ceramic btn-subtle" id="update-block-btn">Use v${newer.version}</button></p>` : ''}
      <ul class="problem-list" id="inspector-problems" ${ownProblems.length ? '' : html`hidden`}>${ownProblems.map((p) => html`<li>${p.message}</li>`)}</ul>
      <div class="settings-grid">
        ${params.length === 0 ? html`<p class="muted meta">This block has no parameters.</p>` : ''}
        ${params.map(
          ([name, p]) => html`
            <label class="field">
              <span class="muted">${p.title || name}${required.has(name) && p.default === undefined ? ' *' : ''} <code class="meta">${name}</code></span>
              <input class="mono" data-bind="${name}" value="${inst.bind?.[name] ?? ''}"
                placeholder="${p.default !== undefined ? `default: ${p.default}` : required.has(name) ? 'required' : ''}" spellcheck="false" />
            </label>
          `
        )}
      </div>
      ${templateParams.length && params.length
        ? html`<p class="muted meta">Insert an input into the focused field:
            ${templateParams.map((tp) => html`<button type="button" class="chip" data-insert-param="${tp}">${tp}</button>`)}</p>`
        : ''}
      ${isMerge
        ? html`<label class="field"><span class="muted">Only documents matching <small>(key=value per line, narrows the block's own selection)</small></span>
            <textarea class="mono" rows="2" data-inst-select placeholder="name=web">${Object.entries(inst.select ?? {}).map(([k, v]) => `${k}=${v}`).join('\n')}</textarea></label>`
        : ''}
      ${isInto
        ? html`<label class="field"><span class="muted">Only blocks at <small>(e.g. resource.aws_s3_bucket.logs)</small></span>
            <input class="mono" data-inst-address value="${inst.address ?? ''}" placeholder="${b.placement.address ?? ''}" /></label>`
        : ''}
      <label class="inline-row"><input type="checkbox" id="override-toggle" ${inst.override !== undefined ? html`checked` : ''} /> <span>Override this block's text in this template</span></label>
    `
  );
  container.querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLButtonElement>('input, textarea, button').forEach((el) => {
    if (!editable()) el.disabled = true;
  });

  if (inst.override !== undefined) {
    $('override-pane').hidden = false;
    const onChange = (value: string) => {
      const current = selected ? composition.files[selected.file]?.blocks[selected.inst] : undefined;
      if (editable() && current && current.override !== undefined && current.override !== value) {
        current.override = value;
        contentChanged();
      }
    };
    overrideEditor ??= touch.matches
      ? createPlainEditor($('override-editor'), { value: '', onChange })
      : createEditor($('override-editor'), { value: '', format: b.format, onChange });
    overrideEditor.setLanguage(b.format);
    overrideEditor.setValue(inst.override);
    overrideEditor.setReadOnly(!editable());
  }
}

let lastFocusedBind: HTMLInputElement | null = null;

function bindInspectorEvents(): void {
  const container = $('inspector');
  container.addEventListener('focusin', (e) => {
    const t = e.target as HTMLElement;
    if (t instanceof HTMLInputElement && t.dataset.bind) lastFocusedBind = t;
  });
  container.addEventListener('input', (e) => {
    const inst = selected ? composition.files[selected.file]?.blocks[selected.inst] : undefined;
    if (!inst) return;
    const t = e.target as HTMLInputElement | HTMLTextAreaElement;
    if (t.dataset.bind !== undefined) {
      inst.bind ??= {};
      if (t.value === '') delete inst.bind[t.dataset.bind];
      else inst.bind[t.dataset.bind] = t.value;
      if (Object.keys(inst.bind).length === 0) delete inst.bind;
    } else if (t.hasAttribute('data-inst-select')) {
      const sel: Record<string, string> = {};
      for (const line of t.value.split('\n')) {
        const [k, ...rest] = line.split('=');
        if (k.trim() && rest.length) sel[k.trim()] = rest.join('=').trim();
      }
      inst.select = Object.keys(sel).length ? sel : undefined;
    } else if (t.hasAttribute('data-inst-address')) {
      inst.address = t.value.trim() || undefined;
    } else {
      return;
    }
    contentChanged();
  });
  container.addEventListener('change', (e) => {
    const t = e.target as HTMLInputElement;
    if (t.id !== 'override-toggle' || !selected) return;
    const inst = composition.files[selected.file].blocks[selected.inst];
    inst.override = t.checked ? (blocksById.get(inst.block)?.body ?? '') : undefined;
    structureChanged();
  });
  container.addEventListener('click', (e) => {
    const t = e.target as HTMLElement;
    if (t.dataset.insertParam && lastFocusedBind) {
      const input = lastFocusedBind;
      const token = `{{% .${t.dataset.insertParam} %}}`;
      const start = input.selectionStart ?? input.value.length;
      input.value = input.value.slice(0, start) + token + input.value.slice(input.selectionEnd ?? start);
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.focus();
    }
    if (t.id === 'update-block-btn' && selected) {
      const inst = composition.files[selected.file].blocks[selected.inst];
      const b = blocksById.get(inst.block);
      const newer = b && newerVersion(b);
      if (newer) {
        inst.block = newer.id;
        structureChanged();
      }
    }
  });
}

const statusTone = (s: Template['status']) => (s === 'published' ? 'ok' : s === 'in_review' ? 'warn' : 'neutral');

// ---- Header, saving, lifecycle ------------------------------------------------------------------

function renderHeader(): void {
  $('tpl-title').textContent = template ? `${template.name} · v${template.version}` : 'New template';
  setHtml($('tpl-status'), template ? pill(STATUS_LABEL[template.status], statusTone(template.status)) : '');
  const note = $('review-note');
  note.hidden = !(template?.reviewNote && template.status === 'draft');
  note.textContent = template?.reviewNote ? `Changes requested by ${template.reviewedBy ?? 'a reviewer'}: ${template.reviewNote}` : '';
  const ro = $('readonly-note');
  ro.hidden = editable();
  ro.textContent = template?.status === 'in_review'
    ? 'This version is waiting for review and can’t be edited.'
    : 'Published versions never change. Use “New version” to edit a copy.';
  const admin = me?.role === 'admin';
  $('save-btn').hidden = !editable();
  $('submit-btn').hidden = template?.status !== 'draft';
  $('publish-btn').hidden = !(admin && template?.status === 'in_review');
  $('request-changes-btn').hidden = !(admin && template?.status === 'in_review');
  $('new-version-btn').hidden = !(template && (template.status === 'published' || template.status === 'deprecated'));
  syncVersionAdmin(template, me);
  if (template?.hiddenAt) $('tpl-status').insertAdjacentHTML('beforeend', ' <span class="pill" title="Hidden from the library and pickers">hidden</span>');
  const use = $<HTMLAnchorElement>('use-link');
  use.hidden = template?.status !== 'published';
  if (template) use.href = `/templates/use?id=${template.id}`;
  $<HTMLInputElement>('f-slug').disabled = Boolean(template);
  for (const id of ['f-name', 'f-description']) $<HTMLInputElement>(id).disabled = !editable();
  $<HTMLButtonElement>('new-file-drop').hidden = !editable();
  $<HTMLButtonElement>('add-file-btn').disabled = !editable();
}

function showErrors(title: string | null, list: string[] = []): void {
  const e = $('editor-errors');
  e.hidden = !title;
  e.replaceChildren();
  if (!title) return;
  e.append(Object.assign(document.createElement('strong'), { textContent: title }));
  if (list.length) {
    const ul = document.createElement('ul');
    ul.append(...list.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
    e.append(ul);
  }
}

/** Why something just pressed didn't happen: the message is above the tabs' content, maybe off screen. */
function refuse(title: string, list: string[] = []): void {
  showErrors(title, list);
  $('editor-errors').scrollIntoView({ block: 'nearest' });
}

/** The address names the version on screen and the tab, without reloading. */
function showAddress(): void {
  history.replaceState(null, '', `/templates/edit${template ? `?id=${template.id}` : ''}${location.hash}`);
}

function input() {
  return {
    slug: $<HTMLInputElement>('f-slug').value.trim(),
    name: $<HTMLInputElement>('f-name').value.trim(),
    description: $<HTMLInputElement>('f-description').value.trim(),
    parametersSchema: schema,
    composition,
    exampleValues: examples,
  };
}

let saving: Promise<boolean> | null = null;

/** Saves the draft; pressed again while it's saving, it waits for that one. */
const save = (): Promise<boolean> => (saving ??= saveNow().finally(() => (saving = null)));

async function saveNow(): Promise<boolean> {
  const sent = edits;
  const r = await saveTemplate(template?.id ?? null, input());
  if (!r.ok) {
    refuse(r.error, r.problems);
    return false;
  }
  showErrors(null);
  template = r.data;
  dirty = edits !== sent;
  showAddress();
  versions = [];
  if (tabs.current() === 'history') void loadHistory();
  if (!dirty) $('save-status').textContent = `Saved ${new Date().toLocaleTimeString()}`;
  renderHeader();
  return true;
}

async function act(action: 'submit' | 'publish' | 'request-changes' | 'new-version'): Promise<void> {
  if (!template) return;
  while (action === 'submit' && dirty) if (!(await save())) return;
  let note: string | undefined;
  if (action === 'request-changes') {
    note = (await openTextModal({ title: 'Request changes', description: 'The template goes back to draft with your note.', label: 'What needs to change?', confirmLabel: 'Send back' })) ?? undefined;
    if (!note) return;
  }
  const r = await lifecycle<{ id: string }>('template', template.id, action, note);
  if (!r.ok) return refuse(r.error);
  if (action === 'new-version') tabs.select('template');
  await open(action === 'new-version' ? r.data.id : template.id);
}

// ---- Preview ------------------------------------------------------------------------------------

const pane = createPreviewPane({ tabs: 'file-tabs', editor: 'preview-editor', path: 'file-path', copy: 'copy-file-btn', policy: 'policy-panel' });

let lastOutput: Pick<PreviewResult, 'files' | 'problems'> = { files: [], problems: [] };
let previewNumber = 0;

const refreshPreview = debounce(async () => {
  const n = ++previewNumber;
  if (composition.files.length === 0) {
    problems = [];
    renderProblems();
    lastOutput = { files: [], problems: [] };
    pane.show({ ...lastOutput, values: {} });
    return;
  }
  const r = await preview({ composition, parametersSchema: schema, values: examples });
  if (n !== previewNumber) return; // a newer one is on its way
  if (!r.ok) return showErrors(r.error);
  lastOutput = r.data;
  problems = r.data.problems;
  renderProblems();
  pane.show(r.data);
  markProblems();
});

/** Updates problem markers in place: re-rendering would steal focus from inputs being typed in. */
function markProblems(): void {
  document.querySelectorAll<HTMLElement>('#files [data-select]').forEach((row) => {
    const [file, inst] = row.dataset.select!.split(':').map(Number);
    const failed = problemsFor(file, inst).length > 0;
    row.classList.toggle('has-problem', failed);
    row.querySelector<HTMLElement>('.problem-dot')!.hidden = !failed;
  });
  const list = document.getElementById('inspector-problems');
  if (list && selected) {
    const own = problemsFor(selected.file, selected.inst);
    list.hidden = own.length === 0;
    setHtml(list, own.map((p) => html`<li>${p.message}</li>`));
  }
}

function renderProblems(): void {
  const list = $('problems');
  list.hidden = problems.length === 0;
  count('output', problems.length, plural(problems.length, 'problem'), true);
  setHtml(list, problems.map((p) => html`<li>${p.file ? html`<code>${p.file}</code>: ` : ''}${p.block ? html`<strong>${p.block}</strong>: ` : ''}${p.message}</li>`));
}

// ---- Tabs ----------------------------------------------------------------------------------------

const plural = (n: number, what: string) => `${n} ${what}${n === 1 ? '' : 's'}`;

/** The number on a tab; label is what a screen reader hears. */
function count(tab: string, n: number, label: string, bad = false): void {
  const el = $(`count-${tab}`);
  el.hidden = n === 0;
  el.textContent = String(n);
  el.setAttribute('aria-label', label);
  el.classList.toggle('bad', bad);
}

const DOCK_KEY = 'kintsugi_builder_output_beside';
let docked = true;
try {
  docked = localStorage.getItem(DOCK_KEY) !== 'no';
} catch {
  // storage blocked: the default
}

/** The output sits beside Template and Inputs on wide screens, unless turned off. */
function showDock(): void {
  const tab = $('ws-body').dataset.tab;
  const beside = docked && wide.matches && (tab === 'template' || tab === 'inputs');
  $('ws-body').classList.toggle('docked', beside);
  $('panel-output').hidden = tab !== 'output' && !beside;
  $('dock-btn').hidden = tab !== 'template' && tab !== 'inputs';
  $('dock-btn').setAttribute('aria-pressed', String(docked));
}

$('dock-btn').addEventListener('click', () => {
  docked = !docked;
  try {
    localStorage.setItem(DOCK_KEY, docked ? 'yes' : 'no');
  } catch {
    // kept for this visit only
  }
  showDock();
});
wide.addEventListener('change', showDock);

// ---- History ---------------------------------------------------------------------------------------

/** Every version of this template we may see, newest first; loaded when the tab is opened. */
let versions: Template[] = [];
let diff: DiffView | null = null;
const NOW = 'now';

const current = (): Definition => ({ ...input() });

async function loadBlocksOf(compositions: Composition[]): Promise<void> {
  // Hidden block versions leave the library (and the palette) but a template
  // that pins one still needs it: fetch those by id.
  const missing = new Set(compositions.flatMap((c) => c.files.flatMap((f) => f.blocks.map((b) => b.block))).filter((id) => id && !blocksById.has(id)));
  for (const b of await Promise.all([...missing].map((id) => getBlock(id).catch(() => null)))) {
    if (b) blocksById.set(b.id, b);
  }
}

async function loadHistory(): Promise<void> {
  const shown = template;
  $('history-view').hidden = !shown;
  $('history-empty').hidden = Boolean(shown);
  $('history-empty').textContent = 'Versions appear here once the template is saved.';
  if (!shown) return;
  if (!versions.some((v) => v.id === shown.id)) {
    try {
      const all = (await listTemplates(me?.role === 'admin')).filter((t) => t.slug === shown.slug);
      if (!all.some((v) => v.id === shown.id)) all.push(shown); // hidden from this list, but open here
      versions = all.sort((a, b) => b.version - a.version);
      await loadBlocksOf(versions.map((v) => v.composition));
    } catch (err) {
      return showErrors(`Could not load the versions: ${(err as Error).message}`);
    }
    if (template !== shown) return; // another version was opened meanwhile
    const label = (v: Template) => `v${v.version} · ${STATUS_LABEL[v.status]}`;
    const options = versions.map((v) => html`<option value="${v.id}">${label(v)}</option>`);
    setHtml($('diff-from'), options);
    setHtml($('diff-to'), [html`<option value="${NOW}">v${shown.version} · as shown here</option>`, ...options]);
    $<HTMLSelectElement>('diff-from').value = (previousVersion(versions, shown) ?? shown).id;
    $<HTMLSelectElement>('diff-to').value = NOW;
    count('history', versions.length, plural(versions.length, 'version'));
    renderVersions();
  }
  await showDiff();
}

function renderVersions(): void {
  setHtml(
    $('history-tbody'),
    versions.map(
      (v) => html`
        <tr>
          <td><strong>v${v.version}</strong>${v.id === template?.id ? html` ${pill('open here', 'neutral')}` : ''}${v.hiddenAt ? html` ${pill('hidden', 'neutral')}` : ''}</td>
          <td>${pill(STATUS_LABEL[v.status], statusTone(v.status))}</td>
          <td class="break-all">${v.createdBy || '—'}</td>
          <td class="break-all">${v.reviewedBy || '—'}</td>
          <td class="muted">${new Date(v.updatedAt).toLocaleString()}</td>
          <td>
            ${v.id === template?.id ? '' : html`<div class="btn-row"><button type="button" class="btn-ceramic btn-subtle" data-open-version="${v.id}">Open</button>
              <button type="button" class="btn-ceramic btn-subtle" data-compare-version="${v.id}">Compare</button></div>`}
          </td>
        </tr>`
    )
  );
}

/** A version's generated files, with its own example values. */
async function outputOf(id: string): Promise<Pick<PreviewResult, 'files' | 'problems'>> {
  const v = id === NOW ? current() : versions.find((x) => x.id === id)!;
  if (v.composition.files.length === 0) return { files: [], problems: [] };
  const r = await preview({ composition: v.composition, parametersSchema: v.parametersSchema, values: v.exampleValues });
  if (!r.ok) throw new Error(r.error);
  return r.data;
}

let diffNumber = 0;

async function showDiff(): Promise<void> {
  const n = ++diffNumber;
  const [from, to] = ['diff-from', 'diff-to'].map((id) => $<HTMLSelectElement>(id).value);
  const output = $<HTMLSelectElement>('diff-what').value === 'output';
  const status = $('diff-status');
  let before = '';
  let after = '';
  try {
    if (output) {
      status.textContent = 'Generating…';
      [before, after] = (await Promise.all([outputOf(from), outputOf(to)])).map(joinFiles);
    } else {
      const text = (id: string) => describeTemplate(id === NOW ? current() : versions.find((v) => v.id === id)!, (b) => blocksById.get(b));
      [before, after] = [text(from), text(to)];
    }
  } catch (err) {
    if (n === diffNumber) status.textContent = `Could not compare them: ${(err as Error).message}`;
    return;
  }
  if (n !== diffNumber) return;
  diff ??= createDiff($('diff-editor'));
  diff.show(before, after);
  const about = output ? ' Each version is generated with its own example values.' : '';
  status.textContent = (before === after ? (output ? 'Both generate the same files.' : 'No differences.') : 'Removed lines are red, added lines are green.') + about;
}

for (const id of ['diff-from', 'diff-to', 'diff-what']) $(id).addEventListener('change', () => void showDiff());
$('history-tbody').addEventListener('click', async (e) => {
  const data = (e.target as HTMLElement).closest<HTMLButtonElement>('button')?.dataset;
  if (data?.compareVersion) {
    $<HTMLSelectElement>('diff-from').value = data.compareVersion;
    await showDiff();
    $('diff-status').scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }
  if (data?.openVersion) {
    if (dirty && editable()) {
      const leave = await openConfirmModal({ title: 'Leave your changes?', description: 'This draft has changes that aren’t saved. Opening another version drops them.', confirmLabel: 'Open the other version', requireCode: false, danger: true });
      if (leave === null) return;
    }
    await open(data.openVersion);
  }
});

// ---- Change handling -------------------------------------------------------------------------------

function markDirty(): void {
  dirty = true;
  edits++;
  $('save-status').textContent = 'Unsaved changes';
}

/** Text-level edits: no re-render of the file list (keeps focus while typing). */
function contentChanged(): void {
  markDirty();
  refreshPreview();
}

function structureChanged(): void {
  markDirty();
  renderFiles();
  renderInspector();
  refreshPreview();
}

function renderExamples(): void {
  renderParamsForm($('examples-form'), schema, examples, (v) => {
    examples = v;
    contentChanged();
  });
  $('examples-form').querySelectorAll<HTMLInputElement | HTMLSelectElement>('input, select').forEach((el) => (el.disabled = !editable()));
}

// ---- Events --------------------------------------------------------------------------------------------

$('palette-search').addEventListener('input', renderPalette);
$('palette').addEventListener('click', (e) => {
  const t = e.target as HTMLElement;
  // In the sheet the whole row is the button: there's nothing to drag.
  const id = t.closest<HTMLButtonElement>('button[data-add-block]')?.dataset.addBlock ?? (narrow.matches ? t.closest<HTMLElement>('[data-block]')?.dataset.block : undefined);
  if (id) addBlock(id, addTarget ?? 'selected');
});
$('new-file-drop').addEventListener('click', () => openPalette('new'));
$('palette-close').addEventListener('click', () => paletteDialog.close());
paletteDialog.addEventListener('close', () => setAddTarget(null));
narrow.addEventListener('change', layoutPalette);
layoutPalette();
$('palette').addEventListener('dragstart', (e) => {
  const item = (e.target as HTMLElement).closest<HTMLElement>('[data-block]');
  if (!item || !editable()) return;
  e.dataTransfer?.setData('application/x-kintsugi-block', item.dataset.block!);
  e.dataTransfer!.effectAllowed = 'copy';
});

// Drop targets: existing files and the "new file" zone.
document.addEventListener('dragover', (e) => {
  const zone = (e.target as HTMLElement).closest<HTMLElement>('[data-drop]');
  if (!zone || !e.dataTransfer?.types.includes('application/x-kintsugi-block')) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = 'copy';
  document.querySelectorAll('.drop-target').forEach((z) => z.classList.remove('drop-target'));
  zone.classList.add('drop-target');
});
document.addEventListener('dragleave', (e) => (e.target as HTMLElement).closest?.('[data-drop]')?.classList.remove('drop-target'));
document.addEventListener('drop', (e) => {
  const zone = (e.target as HTMLElement).closest<HTMLElement>('[data-drop]');
  const id = e.dataTransfer?.getData('application/x-kintsugi-block');
  document.querySelectorAll('.drop-target').forEach((z) => z.classList.remove('drop-target'));
  if (!zone || !id) return;
  e.preventDefault();
  addBlock(id, zone.dataset.drop === 'new' ? 'new' : Number(zone.dataset.drop));
});

$('files').addEventListener('click', (e) => {
  const t = e.target as HTMLElement;
  const btn = t.closest<HTMLButtonElement>('button');
  if (btn?.dataset.addTo) return openPalette(Number(btn.dataset.addTo));
  if (btn?.dataset.move) {
    const [fi, i, d] = btn.dataset.move.split(':').map(Number);
    const list = composition.files[fi].blocks;
    [list[i], list[i + d]] = [list[i + d], list[i]];
    selected = { file: fi, inst: i + d };
    return structureChanged();
  }
  if (btn?.dataset.removeInst) {
    const [fi, i] = btn.dataset.removeInst.split(':').map(Number);
    composition.files[fi].blocks.splice(i, 1);
    selected = null;
    return structureChanged();
  }
  if (btn?.dataset.removeFile) {
    composition.files.splice(Number(btn.dataset.removeFile), 1);
    selected = null;
    return structureChanged();
  }
  const row = t.closest<HTMLElement>('[data-select]');
  if (row?.dataset.select) {
    const [file, inst] = row.dataset.select.split(':').map(Number);
    // Pressing the open one again closes it.
    selected = selected?.file === file && selected.inst === inst ? null : { file, inst };
    setAddTarget(null);
    renderFiles();
    renderInspector();
    $('files').querySelector<HTMLElement>(`[data-select="${file}:${inst}"]`)?.focus({ preventScroll: true });
  }
});
$('files').addEventListener('keydown', (e) => {
  const row = e.target as HTMLElement;
  // Only the row itself: Enter on one of its buttons presses that button.
  if (row.dataset.select && (e.key === 'Enter' || e.key === ' ')) {
    e.preventDefault();
    row.click();
  }
});
$('files').addEventListener('input', (e) => {
  const t = e.target as HTMLInputElement;
  if (t.dataset.filePath !== undefined) {
    composition.files[Number(t.dataset.filePath)].path = t.value;
    contentChanged();
  }
});
$('files').addEventListener('change', (e) => {
  const t = e.target as HTMLSelectElement;
  if (t.dataset.fileFormat !== undefined) {
    composition.files[Number(t.dataset.fileFormat)].format = t.value as Format;
    structureChanged();
  }
});
$('add-file-btn').addEventListener('click', () => {
  composition.files.push({ path: `{{% .app %}}/file-${composition.files.length + 1}.yaml`, format: 'k8s-yaml', blocks: [] });
  structureChanged();
});
for (const id of ['f-name', 'f-slug', 'f-description']) $(id).addEventListener('input', markDirty);
$('save-btn').addEventListener('click', () => save());
document.addEventListener('keydown', (e) => {
  if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== 's') return;
  e.preventDefault(); // not the browser's "save page"
  if (!e.repeat && editable() && $('tpl-fields').dataset.ready) void save();
});
$('submit-btn').addEventListener('click', () => act('submit'));
$('publish-btn').addEventListener('click', () => act('publish'));
$('request-changes-btn').addEventListener('click', () => act('request-changes'));
$('new-version-btn').addEventListener('click', () => act('new-version'));
window.addEventListener('beforeunload', (e) => {
  if (dirty && editable()) e.preventDefault();
});
bindInspectorEvents();

// ---- Load --------------------------------------------------------------------------------------------------

/** Shows a version in place (a new template without id), keeping the tab. Returns false if it can't be read. */
async function open(id: string | null): Promise<boolean> {
  try {
    const next = id ? await getTemplate(id) : null;
    await loadBlocksOf(next ? [next.composition] : []);
    template = next;
  } catch (err) {
    showErrors(`Could not load the template: ${(err as Error).message}`);
    return false;
  }
  showErrors(null);
  $<HTMLInputElement>('f-name').value = template?.name ?? '';
  $<HTMLInputElement>('f-slug').value = template?.slug ?? '';
  $<HTMLInputElement>('f-description').value = template?.description ?? '';
  if (template) {
    schema = template.parametersSchema;
    examples = { ...template.exampleValues };
    composition = structuredClone(template.composition);
  } else {
    schema = { properties: { app: { type: 'string', title: 'App name', pattern: '^[a-z][a-z0-9-]{0,40}$' } }, required: ['app'] };
    examples = { app: 'demo' };
    composition = { files: [] };
  }
  selected = null;
  dirty = false;
  problems = [];
  versions = [];
  showAddress();
  renderHeader();
  renderPalette();
  countInputs();
  renderSchemaEditor($('schema-editor'), schema, (s) => {
    schema = s;
    countInputs();
    renderExamples();
    contentChanged();
  }, !editable());
  renderExamples();
  renderFiles();
  renderInspector();
  refreshPreview();
  $('save-status').textContent = template ? `Last saved ${new Date(template.updatedAt).toLocaleString()}` : '';
  if (tabs.current() === 'history') await loadHistory();
  return true;
}

function countInputs(): void {
  const n = Object.keys(schema.properties ?? {}).length;
  count('inputs', n, plural(n, 'input'));
}

const tabs = bindTabs(document.querySelector<HTMLElement>('.ws-tabs')!, (name) => {
  $('ws-body').dataset.tab = name;
  showDock();
  if (name === 'history' && $('tpl-fields').dataset.ready) void loadHistory();
});

async function main(): Promise<void> {
  try {
    [me, blocks] = await Promise.all([fetchMe(), listBlocks()]);
  } catch (err) {
    showErrors(`Could not load the blocks: ${(err as Error).message}`);
    return;
  }
  blocksById = new Map(blocks.map((b) => [b.id, b]));
  if (!(await open(idFromURL()))) return;
  bindVersionAdmin('template', () => template, (m) => refuse(m), () => void open(template!.id));
  $<HTMLFieldSetElement>('tpl-fields').disabled = false;
  $('tpl-fields').dataset.ready = 'true';
}

void main();
