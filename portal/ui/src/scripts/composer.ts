// portal/ui/src/scripts/composer.ts — the template builder: one page with a tab
// each for the template (its files' text), its inputs, its output and its history.
import { fetchMe, type Operator } from '../lib/api';
import { bindVersionAdmin, syncVersionAdmin } from '../lib/catalog-admin';
import {
  CATEGORIES,
  FORMATS,
  STATUS_LABEL,
  addBlock,
  bySlug,
  getTemplateText,
  idFromURL,
  latestPublished,
  lifecycle,
  listBlocks,
  listTemplateTexts,
  preview,
  saveTemplate,
  type Block,
  type Format,
  type PreviewResult,
  type Problem,
  type Schema,
  type Template,
  type TextFile,
} from '../lib/catalog';
import { createDiff, problemLine, type DiffView } from '../lib/editor';
import { createFrameEditor, createFrameFields, type FrameAction } from '../lib/frame-editor';
import { defaultBinding, deleteBlock, fits, formatOf, lineAbove, ownText, placeholder, removeFrame, splitLines, withNewInputs } from '../lib/frames';
import { html, setHtml } from '../lib/html';
import { openConfirmModal, openTextModal } from '../lib/modal';
import { renderParamsForm, renderSchemaEditor } from '../lib/params';
import { createPreviewPane, debounce } from '../lib/preview';
import { pill } from '../lib/status';
import { paramsInOrder } from '../lib/schema';
import { bindTabs } from '../lib/tabs';
import { createUndo, type Step } from '../lib/undo';
import { describeTemplate, joinFiles, previousVersion, type Definition } from '../lib/template-history';

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

let me: Operator | null = null;
let template: Template | null = null;
let blocks: Block[] = [];
let schema: Schema = { properties: {}, required: [] };
let examples: Record<string, unknown> = {};
/** Files are replaced, never changed in place. */
let files: TextFile[] = [];
/** The file on screen. */
let selected = 0;
let problems: Problem[] = [];
let dirty = false;

// Same width as the stylesheet: below it the palette is opened by "Add block".
const narrow = window.matchMedia('(max-width: 1100px)');
const wide = window.matchMedia('(min-width: 1281px)');
const touch = window.matchMedia('(pointer: coarse)');
// Phones get the text in fields with touch-sized controls, whatever the pointer.
const fields = touch.matches || window.matchMedia('(max-width: 640px)').matches;
const editable = () => !template || template.status === 'draft';
const isEmpty = (f: TextFile) => f.text.trim() === '' && f.frames.length === 0;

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

const paletteDialog = $<HTMLDialogElement>('palette-dialog');

/** A column beside the files on a wide screen, a sheet over the page on a narrow one. */
function layoutPalette(): void {
  if (paletteDialog.open) paletteDialog.close();
  // Not show(): it would move the focus here.
  paletteDialog.toggleAttribute('open', !narrow.matches);
}

// ---- Files ------------------------------------------------------------------------------

/** Problems carry the generated path, so it's matched with the path's placeholders open. */
function problemsOf(fi: number): Problem[] {
  const path = files[fi].path;
  const pattern = path.split(/\{\{%.*?%\}\}/).map((s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  const generated = new RegExp(`^${pattern.join('.*')}$`);
  return problems.filter((p) => p.file !== undefined && (p.file === path || generated.test(p.file)));
}

const textEditor = (fields ? createFrameFields : createFrameEditor)($('template-text'), {
  onChange: (change) => {
    files[selected] = { ...files[selected], ...change };
    contentChanged();
  },
  onAction: frameAction,
  newest: (f) => {
    const published = latestPublished(bySlug(blocks).get(f.slug) ?? []);
    return published && published.version > f.version ? published.version : undefined;
  },
});

/** The shortest end of a path that tells the files apart. */
function tabLabel(path: string): string {
  const parts = path.split('/');
  for (let n = 1; n < parts.length; n++) {
    const end = parts.slice(-n).join('/');
    if (files.filter((f) => f.path === end || f.path.endsWith(`/${end}`)).length === 1) return end;
  }
  return path || 'no path';
}

function renderFileTabs(): void {
  setHtml($('template-files'), [
    ...files.map((f, i) => {
      const failed = problemsOf(i).length > 0;
      return html`<button type="button" class="btn-ceramic ${i === selected ? '' : 'btn-subtle'}" data-file-tab="${i}" title="${f.path}" aria-pressed="${String(i === selected)}"
        >${failed ? html`<span class="problem-dot" title="Has problems">●</span> ` : ''}${tabLabel(f.path)}</button>`;
    }),
    editable() ? html`<button type="button" class="btn-ceramic btn-subtle" id="add-file-btn">+ File</button>` : '',
  ]);
}

/** reveal: a line (0-based) to bring into view. */
function renderFile(reveal?: number): void {
  selected = Math.max(0, Math.min(selected, files.length - 1));
  renderFileTabs();
  const file = files.at(selected);
  $('file-view').hidden = !file;
  $('no-files').hidden = Boolean(file);
  if (!file) return;
  const path = $<HTMLInputElement>('f-path');
  if (path.value !== file.path) path.value = file.path;
  $<HTMLSelectElement>('f-format').value = file.format;
  for (const el of [path, $<HTMLSelectElement>('f-format')]) el.disabled = !editable();
  $('remove-file-btn').hidden = !editable();
  $('empty-hint').hidden = !isEmpty(file) || !editable();
  textEditor.show(file, !editable(), reveal);
  showFileProblems();
}

function showFileProblems(): void {
  if (!files[selected]) return;
  const own = problemsOf(selected);
  const list = $('file-problems');
  list.hidden = own.length === 0;
  setHtml(list, own.map((p) => html`<li>${p.block ? html`<strong>${p.block}</strong>: ` : ''}${p.message}</li>`));
  textEditor.setProblems(own.flatMap((p) => {
    const line = problemLine(p.message);
    return line ? [{ line, message: p.message }] : [];
  }));
}

function selectFile(i: number): void {
  selected = i;
  steps.select(selected);
  renderFile();
}

/** A note above the text: what just happened, or what couldn't be converted. */
function note(text: string, list: string[] = []): void {
  const el = $('file-note');
  el.hidden = !text;
  setHtml(el, html`${text}${list.length ? html`<ul>${list.map((l) => html`<li>${l}</li>`)}</ul>` : ''}`);
}

const diffDialog = $<HTMLDialogElement>('original-dialog');
let originalDiff: DiffView | null = null;

function frameAction(action: FrameAction, i: number): void {
  const file = files[selected];
  const frame = file.frames[i];
  if (action === 'original') {
    $('original-title').textContent = `${frame.name} v${frame.version}`;
    diffDialog.showModal();
    originalDiff ??= createDiff($('original-diff'));
    originalDiff.show(`${frame.original}\n`, `${ownText(file.text, file.frames, i)}\n`);
    return;
  }
  if (!editable()) return;
  files[selected] = { unframe: removeFrame, delete: deleteBlock, above: lineAbove }[action](file, i);
  structureChanged(action === 'above' ? frame.start : undefined);
  if (!touch.matches) textEditor.focus();
}

// ---- Adding a block ---------------------------------------------------------------------------

const blockDialog = $<HTMLDialogElement>('block-dialog');
let adding: { block: Block; asNewFile: boolean; bind: Record<string, string> } | null = null;

/** Asks for the block's settings, if it has any, and adds it to the file on screen or a new one. */
function pickBlock(id: string, asNewFile = false): void {
  const block = blocks.find((b) => b.id === id);
  if (!block || !editable()) return;
  if (paletteDialog.matches(':modal')) paletteDialog.close();
  const file = files.at(selected);
  adding = { block, asNewFile: asNewFile || !file || !(isEmpty(file) || fits(file.format, block.format)), bind: defaultBinding(block, schema) };
  if (Object.keys(block.parametersSchema.properties ?? {}).length === 0) {
    void confirmBlock();
    return;
  }
  renderBlockDialog();
  blockDialog.showModal();
  // Not on a touch screen, where the keyboard would cover the rest.
  const firstEmpty = [...$('block-fields').querySelectorAll('input')].find((el) => el.value === '' && el.required);
  if (!touch.matches) (firstEmpty ?? $('block-add-btn')).focus();
}

function renderBlockDialog(errors: Record<string, string> = {}): void {
  const { block: b, asNewFile, bind } = adding!;
  const required = new Set(b.parametersSchema.required ?? []);
  const inputs = Object.keys(schema.properties ?? {});
  $('block-title').textContent = `Add ${b.name}`;
  $('block-about').textContent = [b.description, asNewFile ? 'It goes in a new file.' : ''].filter(Boolean).join(' ');
  $('block-about').hidden = !$('block-about').textContent;
  setHtml(
    $('block-fields'),
    paramsInOrder(b.parametersSchema).map(([name, p]) => {
      const must = required.has(name) && p.default === undefined;
      const id = `setting-${name}`;
      const ask = placeholder(name);
      return html`<div class="field">
        <label class="muted" for="${id}">${p.title || name}${must ? ' *' : ''}</label>
        <input id="${id}" class="mono" data-setting="${name}" value="${bind[name] ?? ''}" spellcheck="false" autocapitalize="none" autocomplete="off" ${must ? html`required` : ''}
          placeholder="${p.default !== undefined ? `default: ${p.default}` : ''}" ${errors[name] ? html`aria-invalid="true" aria-describedby="${id}-error"` : ''} />
        ${errors[name] ? html`<span class="field-error" id="${id}-error">${errors[name]}</span>` : ''}
        <span class="setting-chips">${(must ? inputs : []).map((i) => html`<button type="button" class="chip" data-set="${name}" data-value="${placeholder(i)}" title="Use the input ${i}">${i}</button>`)}
          ${inputs.includes(name) ? '' : html`<button type="button" class="chip" data-set="${name}" data-value="${ask}" title="Adds an input called ${name}">＋ Ask for it</button>`}</span>
      </div>`;
    })
  );
}

const blockError = (message: string) => {
  $('block-error').hidden = !message;
  $('block-error').textContent = message;
};

async function confirmBlock(): Promise<void> {
  const a = adding;
  if (!a) return;
  const { block: b } = a;
  $<HTMLButtonElement>('block-add-btn').disabled = true;
  try {
    for (;;) {
      let at = selected;
      let file = files.at(at);
      const before = file;
      if (!file || a.asNewFile) {
        at = files.length;
        file = { path: newPath(b.slug, b.format), format: b.format, text: '', frames: [] };
      } else if (isEmpty(file) && file.format !== b.format) {
        // An empty file becomes what its first block is.
        const path = formatOf(file.path) === formatOf(`x.${extFor(b.format)}`) ? file.path : file.path.replace(/(\.\w+)?$/, `.${extFor(b.format)}`);
        file = { ...file, path, format: b.format };
      }
      const bind = Object.fromEntries(Object.entries(a.bind).filter(([, v]) => v !== ''));
      const r = await addBlock(file, b.id, bind);
      if (adding !== a) return; // cancelled meanwhile
      if (files.at(selected) !== before) continue; // typed in meanwhile: place it in that text
      if (!r.ok) {
        if (!blockDialog.open) return refuse(`${b.name} wasn’t added: ${r.error}`);
        renderBlockDialog(r.parameters);
        blockError(Object.keys(r.parameters).length ? '' : r.error);
        $('block-fields').querySelector<HTMLElement>('[aria-invalid]')?.focus();
        return;
      }
      files[at] = r.file;
      selected = at;
      const more = withNewInputs(schema, b, bind);
      schema = more.schema;
      adding = null;
      if (blockDialog.open) blockDialog.close();
      showErrors(null);
      structureChanged(r.file.frames[r.added[0]]?.start);
      if (more.added.length) {
        renderInputs();
        note(`The template now asks for ${more.added.join(', ')}. Give ${more.added.length === 1 ? 'it an example value' : 'them example values'} on the Inputs tab.`);
      }
      return;
    }
  } finally {
    $<HTMLButtonElement>('block-add-btn').disabled = false;
  }
}

const extFor = (f: Format) => (f === 'hcl' ? 'tf' : f === 'json' ? 'json' : 'yaml');

/** A path no file has yet. */
function newPath(name: string, format: Format): string {
  const folder = format === 'gha-yaml' ? '.github/workflows' : '{{% .app %}}';
  for (let n = 1; ; n++) {
    const path = `${folder}/${name}${n === 1 ? '' : `-${n}`}.${extFor(format)}`;
    if (!files.some((f) => f.path === path)) return path;
  }
}

const statusTone = (s: Template['status']) => (s === 'published' ? 'ok' : s === 'in_review' ? 'warn' : 'neutral');

// ---- Header, saving, lifecycle ------------------------------------------------------------------

function renderHeader(): void {
  $('tpl-title').textContent = template ? `${template.name} · v${template.version}` : 'New template';
  setHtml($('tpl-status'), template ? pill(STATUS_LABEL[template.status], statusTone(template.status)) : '');
  const review = $('review-note');
  review.hidden = !(template?.reviewNote && template.status === 'draft');
  review.textContent = template?.reviewNote ? `Changes requested by ${template.reviewedBy ?? 'a reviewer'}: ${template.reviewNote}` : '';
  const ro = $('readonly-note');
  ro.hidden = editable();
  ro.textContent = template?.status === 'in_review'
    ? 'This version is waiting for review and can’t be edited.'
    : 'Published versions never change. Use “New version” to edit a copy.';
  const admin = me?.role === 'admin';
  for (const id of ['save-btn', 'undo-btn', 'redo-btn']) $(id).hidden = !editable();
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
  $('add-block-btn').hidden = !editable();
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
    composition: { files },
    exampleValues: examples,
  };
}

let saving: Promise<boolean> | null = null;

/** Saves the draft; pressed again while it's saving, it waits for that one. */
const save = (): Promise<boolean> => (saving ??= saveNow().finally(() => (saving = null)));

async function saveNow(): Promise<boolean> {
  const sent = fingerprint();
  const r = await saveTemplate(template?.id ?? null, input());
  if (!r.ok) {
    refuse(r.error, r.problems);
    return false;
  }
  showErrors(null);
  template = r.data;
  showAddress();
  versions = [];
  if (tabs.current() === 'history') void loadHistory();
  markSaved(sent, `Saved ${new Date().toLocaleTimeString()}`);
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
  // A file not started yet isn't a problem to report; submitting checks for it.
  const started = files.filter((f) => !isEmpty(f));
  if (started.length === 0) {
    problems = [];
    renderProblems();
    lastOutput = { files: [], problems: [] };
    pane.show({ ...lastOutput, values: {} });
    return;
  }
  const r = await preview({ composition: { files: started }, parametersSchema: schema, values: examples });
  if (n !== previewNumber) return; // a newer one is on its way
  if (!r.ok) return showErrors(r.error);
  lastOutput = r.data;
  problems = r.data.problems;
  renderProblems();
  pane.show(r.data);
});

function renderProblems(): void {
  renderFileTabs();
  showFileProblems();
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
let docked = false;
try {
  docked = localStorage.getItem(DOCK_KEY) === 'yes';
} catch {
  // storage blocked: the default
}

/** The output sits beside Template and Inputs on wide screens, if turned on. */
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

async function loadHistory(): Promise<void> {
  const shown = template;
  $('history-view').hidden = !shown;
  $('history-empty').hidden = Boolean(shown);
  $('history-empty').textContent = 'Versions appear here once the template is saved.';
  if (!shown) return;
  if (!versions.some((v) => v.id === shown.id)) {
    try {
      const all = (await listTemplateTexts(me?.role === 'admin')).filter((t) => t.slug === shown.slug);
      if (!all.some((v) => v.id === shown.id)) all.push(shown); // hidden from this list, but open here
      versions = all.sort((a, b) => b.version - a.version);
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
      const text = (id: string) => describeTemplate(id === NOW ? current() : versions.find((v) => v.id === id)!);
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

/** What undo goes back to. Not the slug: it's fixed once the template is saved. */
const content = (): string =>
  JSON.stringify({ name: $<HTMLInputElement>('f-name').value, description: $<HTMLInputElement>('f-description').value, schema, examples, files });

const steps = createUndo<number>();

/** Everything a save sends: compared with what was last saved, undoing back to it counts as saved. */
const fingerprint = (): string => $<HTMLInputElement>('f-slug').value + content();
let saved = { fingerprint: '', label: '' };

function markSaved(print: string, label: string): void {
  saved = { fingerprint: print, label };
  steps.seal();
  showDirty();
}

function showDirty(): void {
  dirty = fingerprint() !== saved.fingerprint;
  $('save-status').textContent = dirty ? 'Unsaved changes' : saved.label;
  $<HTMLButtonElement>('undo-btn').disabled = !steps.canUndo();
  $<HTMLButtonElement>('redo-btn').disabled = !steps.canRedo();
}

/** Typing: nothing typed in is redrawn. */
function contentChanged(): void {
  steps.record({ content: content(), selected, tab: tabs.current() }, document.activeElement);
  showDirty();
  refreshPreview();
}

/** reveal: a line of the file to bring into view. */
function structureChanged(reveal?: number): void {
  note('');
  steps.record({ content: content(), selected, tab: tabs.current() }, null);
  showDirty();
  renderFile(reveal);
  refreshPreview();
}

/** Finds the same field again after a redraw. */
function fieldSelector(el: Element | null): string | null {
  if (!(el instanceof HTMLElement)) return null;
  if (el.id) return `#${CSS.escape(el.id)}`;
  return null;
}

/** The first line (0-based) that differs between two versions of a file. */
function firstChange(a: TextFile | undefined, b: TextFile | undefined): number | undefined {
  if (!a || !b || a.text === b.text) return undefined;
  const [x, y] = [splitLines(a.text), splitLines(b.text)];
  const i = y.findIndex((line, n) => line !== x[n]);
  return i < 0 ? Math.max(0, y.length - 1) : i;
}

function restore(step: Step<number> | null): void {
  if (!step) return;
  const field = fieldSelector(document.activeElement);
  const before = files[selected];
  const was = JSON.parse(step.content);
  $<HTMLInputElement>('f-name').value = was.name;
  $<HTMLInputElement>('f-description').value = was.description;
  ({ schema, examples, files } = was);
  selected = step.selected;
  note('');
  if (step.tab && step.tab !== tabs.current()) tabs.select(step.tab);
  const inText = $('template-text').contains(document.activeElement);
  renderContent(firstChange(before, files[selected]));
  showDirty();
  if (inText && $('template-text').contains(document.activeElement)) return;
  // Keyboard users keep their place: the field they were in, else the tab.
  const again = field ? document.querySelector<HTMLElement>(field) : null;
  const target = again && again.offsetParent && !(again as HTMLButtonElement).disabled ? again : document.querySelector<HTMLElement>('.ws-tabs [aria-selected="true"]');
  target?.focus({ preventScroll: true });
  if (target instanceof HTMLInputElement && target.type === 'text') target.setSelectionRange(target.value.length, target.value.length);
}

const undo = () => restore(editable() ? steps.undo() : null);
const redo = () => restore(editable() ? steps.redo() : null);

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
  if (id) pickBlock(id);
});
$('add-block-btn').addEventListener('click', () => {
  paletteDialog.showModal();
  // Not the search box on a touch screen: the keyboard would cover the list.
  if (touch.matches) $('palette-close').focus();
});
$('palette-close').addEventListener('click', () => paletteDialog.close());
narrow.addEventListener('change', layoutPalette);
layoutPalette();
$('palette').addEventListener('dragstart', (e) => {
  const item = (e.target as HTMLElement).closest<HTMLElement>('[data-block]');
  if (!item || !editable()) return;
  e.dataTransfer?.setData('application/x-kintsugi-block', item.dataset.block!);
  e.dataTransfer!.effectAllowed = 'copy';
});

// The text takes a dragged block wherever it's dropped: the block knows where it goes.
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
  pickBlock(id);
});

$('template-files').addEventListener('click', (e) => {
  const btn = (e.target as HTMLElement).closest<HTMLButtonElement>('button');
  if (btn?.dataset.fileTab) {
    selectFile(Number(btn.dataset.fileTab));
    $('template-files').querySelector<HTMLElement>(`[data-file-tab="${selected}"]`)?.focus();
  }
  if (btn?.id === 'add-file-btn') addFile();
});
$('first-file-btn').addEventListener('click', addFile);
function addFile(): void {
  files.push({ path: newPath('file', 'k8s-yaml'), format: 'k8s-yaml', text: '', frames: [] });
  selected = files.length - 1;
  structureChanged();
  $<HTMLInputElement>('f-path').select();
}
$('remove-file-btn').addEventListener('click', () => {
  files.splice(selected, 1);
  structureChanged();
});
$('f-path').addEventListener('input', () => {
  const file = files[selected];
  const path = $<HTMLInputElement>('f-path').value;
  const format = formatOf(path) ?? (formatOf(file.path) ? 'k8s-yaml' : file.format);
  files[selected] = { ...file, path, format };
  contentChanged();
  renderFileTabs();
  if (format === file.format) return;
  $<HTMLSelectElement>('f-format').value = format;
  textEditor.show(files[selected], false);
});
$('f-format').addEventListener('change', () => {
  files[selected] = { ...files[selected], format: $<HTMLSelectElement>('f-format').value as Format };
  structureChanged();
});
$('block-fields').addEventListener('input', (e) => {
  const t = e.target as HTMLInputElement;
  if (adding && t.dataset.setting) adding.bind[t.dataset.setting] = t.value;
});
$('block-fields').addEventListener('click', (e) => {
  const { set, value } = (e.target as HTMLElement).closest<HTMLElement>('[data-set]')?.dataset ?? {};
  if (!set || !value) return;
  // In place of the text, or at the cursor when some of it is to be kept.
  const field = $<HTMLInputElement>(`setting-${set}`);
  const [from, to] = /^\{\{%[^%]*%\}\}$/.test(field.value) ? [0, field.value.length] : [field.selectionStart ?? field.value.length, field.selectionEnd ?? field.value.length];
  field.setRangeText(value, from, to, 'end');
  field.dispatchEvent(new Event('input', { bubbles: true }));
  if (!touch.matches) field.focus();
});
$('block-form').addEventListener('submit', (e) => {
  e.preventDefault();
  void confirmBlock();
});
$('block-cancel-btn').addEventListener('click', () => blockDialog.close());
blockDialog.addEventListener('close', () => {
  adding = null;
  blockError('');
});
$('original-close').addEventListener('click', () => diffDialog.close());
for (const id of ['f-name', 'f-description']) $(id).addEventListener('input', contentChanged);
$('f-slug').addEventListener('input', showDirty);
$('save-btn').addEventListener('click', () => save());
$('undo-btn').addEventListener('click', undo);
$('redo-btn').addEventListener('click', redo);
// Before the text editor sees them: it has an undo of its own, which doesn't know about frames.
document.addEventListener('keydown', (e) => {
  if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
  const key = e.key.toLowerCase();
  if (key === 's' && !e.shiftKey) {
    e.preventDefault(); // not the browser's "save page"
    e.stopPropagation();
    if (!e.repeat && editable() && $('tpl-fields').dataset.ready) void save();
    return;
  }
  const back = key === 'z' && !e.shiftKey;
  const forward = (key === 'z' && e.shiftKey) || (key === 'y' && !e.shiftKey);
  if (!back && !forward) return;
  // These keep their own undo: text that isn't a step here.
  if ((e.target as HTMLElement).closest('#palette-search, #f-slug') || document.querySelector('dialog:modal')) return;
  e.preventDefault();
  e.stopPropagation();
  if (back) undo();
  else redo();
}, true);
$('submit-btn').addEventListener('click', () => act('submit'));
$('publish-btn').addEventListener('click', () => act('publish'));
$('request-changes-btn').addEventListener('click', () => act('request-changes'));
$('new-version-btn').addEventListener('click', () => act('new-version'));
window.addEventListener('beforeunload', (e) => {
  if (dirty && editable()) e.preventDefault();
});
setHtml($('f-format'), FORMATS.map((f) => html`<option value="${f.value}">${f.label}</option>`));

// ---- Load --------------------------------------------------------------------------------------------------

/** Shows a version in place (a new template without id), keeping the tab. Returns false if it can't be read. */
async function open(id: string | null): Promise<boolean> {
  try {
    template = id ? await getTemplateText(id) : null;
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
    files = template.composition.files as TextFile[];
  } else {
    schema = { properties: { app: { type: 'string', title: 'App name', pattern: '^[a-z][a-z0-9-]{0,40}$' } }, required: ['app'] };
    examples = { app: 'demo' };
    files = [{ path: '{{% .app %}}/app.yaml', format: 'k8s-yaml', text: '', frames: [] }];
  }
  selected = 0;
  problems = [];
  versions = [];
  steps.reset(content(), selected);
  markSaved(fingerprint(), template ? `Last saved ${new Date(template.updatedAt).toLocaleString()}` : '');
  showAddress();
  renderHeader();
  renderPalette();
  renderContent();
  const lost = template?.problems ?? [];
  note(lost.length ? 'This version was made before templates had text, and some of it couldn’t be converted:' : '', lost.map((p) => [p.file, p.block, p.message].filter(Boolean).join(': ')));
  if (tabs.current() === 'history') await loadHistory();
  return true;
}

/** Draws the inputs and files again, from the state. */
function renderContent(reveal?: number): void {
  renderInputs();
  renderFile(reveal);
  refreshPreview();
}

function renderInputs(): void {
  countInputs();
  renderSchemaEditor($('schema-editor'), schema, (s) => {
    schema = s;
    countInputs();
    renderExamples();
    contentChanged();
  }, !editable());
  renderExamples();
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
  if (!(await open(idFromURL()))) return;
  bindVersionAdmin('template', () => template, (m) => refuse(m), () => void open(template!.id));
  $<HTMLFieldSetElement>('tpl-fields').disabled = false;
  $('tpl-fields').dataset.ready = 'true';
}

void main();
