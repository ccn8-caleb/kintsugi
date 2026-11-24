// portal/ui/src/scripts/block-editor.ts — create and edit template blocks.
import { fetchMe, type Operator } from '../lib/api';
import { bindVersionAdmin, syncVersionAdmin } from '../lib/catalog-admin';
import {
  CATEGORIES,
  FORMATS,
  STATUS_LABEL,
  getBlock,
  idFromURL,
  lifecycle,
  listBlocks,
  preview,
  saveBlock,
  type Block,
  type BlockInput,
  type Format,
  type Placement,
  type Schema,
} from '../lib/catalog';
import { createEditor, problemLine } from '../lib/editor';
import { setHtml } from '../lib/html';
import { openTextModal } from '../lib/modal';
import { renderParamsForm, renderSchemaEditor } from '../lib/params';
import { debounce } from '../lib/preview';
import { pill } from '../lib/status';

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const input = (id: string) => $<HTMLInputElement>(id);
const select = (id: string) => $<HTMLSelectElement>(id);

const NEW_BODY = `# Write the fragment here. Add parameters on the left and use them in this text.
`;

let me: Operator | null = null;
let block: Block | null = null; // saved version (null while creating)
let schema: Schema = { properties: {}, required: [] };
let contexts: Block[] = []; // published blocks a merge fragment can be previewed inside
let sampleValues: Record<string, unknown> = {};
let dirty = false;

const isHCL = () => select('f-format').value === 'hcl';
// Phones: view-only (docs/visual-expectations.md §5.4 rule 6). Reviewing,
// publishing and deleting stay available; editing needs a wider screen.
const phone = window.matchMedia('(max-width: 640px)');
const editable = () => !phone.matches && (!block || block.status === 'draft');

// ---- Form <-> block ------------------------------------------------------------------

function fillOptions(sel: HTMLSelectElement, options: { value: string; label: string }[]): void {
  sel.replaceChildren(...options.map((o) => Object.assign(document.createElement('option'), { value: o.value, textContent: o.label })));
}

function modeOptions(): { value: string; label: string }[] {
  return isHCL()
    ? [
        { value: 'append', label: 'append: add top-level blocks' },
        { value: 'into', label: 'into: merge into matching blocks' },
      ]
    : [
        { value: 'document', label: 'document: add new document(s)' },
        { value: 'merge', label: 'merge: merge into existing documents' },
      ];
}

function syncPlacementFields(): void {
  const mode = select('f-mode').value;
  $('merge-fields').hidden = mode !== 'merge';
  $('address-field').hidden = mode !== 'into';
  $('strategy-field').hidden = mode !== 'merge' && mode !== 'into';
}

function parseSelect(text: string): Record<string, string> | undefined {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const [k, ...rest] = line.split('=');
    if (k.trim() && rest.length) out[k.trim()] = rest.join('=').trim();
  }
  return Object.keys(out).length ? out : undefined;
}

function readInput(): BlockInput {
  const mode = select('f-mode').value;
  const placement: Placement = { mode };
  if (mode === 'merge') {
    placement.select = parseSelect($<HTMLTextAreaElement>('f-select').value);
    if (input('f-path').value.trim()) placement.path = input('f-path').value.trim();
  }
  if (mode === 'into') placement.address = input('f-address').value.trim();
  if ((mode === 'merge' || mode === 'into') && select('f-strategy').value) placement.strategy = select('f-strategy').value;
  return {
    slug: input('f-slug').value.trim(),
    name: input('f-name').value.trim(),
    description: $<HTMLTextAreaElement>('f-description').value.trim(),
    category: select('f-category').value as BlockInput['category'],
    format: select('f-format').value as Format,
    body: bodyEditor.getValue(),
    placement,
    requires: input('f-requires').value.split(',').map((s) => s.trim()).filter(Boolean),
    parametersSchema: schema,
  };
}

function fillForm(b: BlockInput): void {
  input('f-name').value = b.name;
  input('f-slug').value = b.slug;
  select('f-category').value = b.category;
  select('f-format').value = b.format;
  $<HTMLTextAreaElement>('f-description').value = b.description;
  fillOptions(select('f-mode'), modeOptions());
  select('f-mode').value = b.placement.mode;
  $<HTMLTextAreaElement>('f-select').value = Object.entries(b.placement.select ?? {}).map(([k, v]) => `${k}=${v}`).join('\n');
  input('f-path').value = b.placement.path ?? '';
  input('f-address').value = b.placement.address ?? '';
  select('f-strategy').value = b.placement.strategy ?? '';
  input('f-requires').value = b.requires.join(', ');
  schema = b.parametersSchema;
  bodyEditor.setValue(b.body);
  bodyEditor.setLanguage(b.format);
  syncPlacementFields();
  renderSchemaEditor($('schema-editor'), schema, (s) => {
    schema = s;
    changed();
  }, !editable());
}

// ---- Header, status and actions ---------------------------------------------------------

function renderHeader(): void {
  $('block-title').textContent = block ? `${block.name} · v${block.version}` : 'New block';
  setHtml($('block-status'), block ? pill(STATUS_LABEL[block.status], block.status === 'published' ? 'ok' : block.status === 'in_review' ? 'warn' : 'neutral') : '');
  const note = $('review-note');
  note.hidden = !(block?.reviewNote && block.status === 'draft');
  note.textContent = block?.reviewNote ? `Changes requested by ${block.reviewedBy ?? 'a reviewer'}: ${block.reviewNote}` : '';

  const ro = $('readonly-note');
  ro.hidden = editable();
  ro.textContent = block?.status === 'in_review'
    ? 'This version is waiting for review and can’t be edited.'
    : 'Published versions never change. Use “New version” to edit a copy.';
  if (phone.matches) ro.textContent = 'Editing blocks needs a wider screen. You can read this version here, and submit, review or publish it.';

  const admin = me?.role === 'admin';
  $('save-btn').hidden = !editable();
  $('submit-btn').hidden = !(block?.status === 'draft');
  $('publish-btn').hidden = !(admin && block?.status === 'in_review');
  $('request-changes-btn').hidden = !(admin && block?.status === 'in_review');
  $('new-version-btn').hidden = !(block && (block.status === 'published' || block.status === 'deprecated'));
  syncVersionAdmin(block, me);
  if (block?.hiddenAt) $('block-status').insertAdjacentHTML('beforeend', ' <span class="pill" title="Hidden from the library and pickers">hidden</span>');
  input('f-slug').disabled = Boolean(block);
  document.querySelectorAll<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>('#block-form input, #block-form select, #block-form textarea')
    .forEach((el) => {
      if (el.id !== 'f-slug') el.disabled = !editable();
    });
}

function showErrors(title: string | null, problems: string[] = []): void {
  const e = $('editor-errors');
  e.hidden = !title;
  e.replaceChildren();
  if (!title) return;
  e.append(Object.assign(document.createElement('strong'), { textContent: title }));
  if (problems.length) {
    const ul = document.createElement('ul');
    ul.append(...problems.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
    e.append(ul);
  }
}

async function save(): Promise<boolean> {
  const r = await saveBlock(block?.id ?? null, readInput());
  if (!r.ok) {
    showErrors(r.error, r.problems);
    return false;
  }
  showErrors(null);
  block = r.data;
  dirty = false;
  history.replaceState(null, '', `/templates/blocks/edit?id=${block.id}`);
  $('save-status').textContent = `Saved ${new Date().toLocaleTimeString()}`;
  renderHeader();
  return true;
}

async function act(action: 'submit' | 'publish' | 'request-changes' | 'new-version'): Promise<void> {
  if (!block) return;
  if (action === 'submit' && dirty && !(await save())) return;
  let note: string | undefined;
  if (action === 'request-changes') {
    note = (await openTextModal({ title: 'Request changes', description: 'The block goes back to draft with your note.', label: 'What needs to change?', confirmLabel: 'Send back' })) ?? undefined;
    if (!note) return;
  }
  const r = await lifecycle<{ id: string }>('block', block.id, action, note);
  if (!r.ok) return showErrors(r.error);
  window.location.href = `/templates/blocks/edit?id=${action === 'new-version' ? r.data.id : block.id}`;
}

// ---- Preview -------------------------------------------------------------------------------

const SAMPLE: Record<string, string> = { name: 'demo', image: 'ghcr.io/acme/demo:1.0.0', team: 'platform', owner: 'platform', env: 'development', resourceName: 'demo', bucketName: 'acme-demo', portalUrl: 'https://portal.example.com' };

/** String values for a block's required parameters, so a context block can render. */
function sampleBind(s: Schema): Record<string, string> {
  const out: Record<string, string> = {};
  for (const name of s.required ?? []) {
    const p = s.properties?.[name];
    if (p?.default !== undefined) continue;
    out[name] = p?.enum?.length ? String(p.enum[0]) : SAMPLE[name] ?? (p?.type === 'string' ? 'example' : '1');
  }
  return out;
}

function renderContexts(): void {
  const current = readInput();
  const fileFamily = (f: string) => (f === 'hcl' ? 'hcl' : 'yaml');
  const options = contexts.filter((c) => fileFamily(c.format) === fileFamily(current.format) && c.slug !== current.slug);
  const sel = select('preview-context');
  const previous = sel.value;
  const preferred = options.find((c) => current.requires.includes(c.slug));
  sel.replaceChildren(
    Object.assign(document.createElement('option'), { value: '', textContent: 'an empty file' }),
    ...options.map((c) => Object.assign(document.createElement('option'), { value: c.id, textContent: c.name }))
  );
  sel.value = options.some((c) => c.id === previous) ? previous : preferred?.id ?? '';
}

const refreshPreview = debounce(async () => {
  const draft = readInput();
  const context = contexts.find((c) => c.id === select('preview-context').value);
  const fileFormat = (context?.format ?? draft.format) as Format;
  const bind: Record<string, string> = {};
  for (const [k, v] of Object.entries(sampleValues)) bind[k] = String(v);
  const r = await preview({
    composition: {
      files: [{
        path: `preview/${draft.slug || 'block'}.${draft.format === 'hcl' ? 'tf' : 'yaml'}`,
        format: fileFormat,
        blocks: [
          ...(context ? [{ block: context.id, bind: sampleBind(context.parametersSchema) }] : []),
          { block: 'draft', bind },
        ],
      }],
    },
    inlineBlocks: { draft: { ...draft, slug: draft.slug || 'draft-block', name: draft.name || 'Draft' } },
  });
  const problemsEl = $('preview-problems');
  if (!r.ok) {
    problemsEl.textContent = r.error;
    problemsEl.hidden = false;
    return;
  }
  const problems = r.data.problems;
  problemsEl.textContent = problems.map((p) => p.message).join(' · ');
  problemsEl.hidden = problems.length === 0;
  previewEditor.setValue(r.data.files[0]?.content ?? '');
  previewEditor.setLanguage(fileFormat);
  // Mark lines in the fragment for problems that came from this block's text.
  bodyEditor.setProblems(
    problems.filter((p) => p.instance === (context ? 1 : 0) || p.instance === -1)
      .map((p) => ({ line: problemLine(p.message) ?? 1, message: p.message }))
  );
});

function changed(): void {
  dirty = true;
  $('save-status').textContent = 'Unsaved changes';
  renderContexts();
  renderParamsForm($('sample-form'), schema, sampleValues, (v) => {
    sampleValues = v;
    refreshPreview();
  });
  refreshPreview();
}

// ---- Setup ------------------------------------------------------------------------------------

fillOptions(select('f-category'), CATEGORIES);
fillOptions(select('f-format'), FORMATS);
const bodyEditor = createEditor($('body-editor'), { value: NEW_BODY, format: 'k8s-yaml', onChange: () => changed() });
const previewEditor = createEditor($('preview-editor'), { value: '', format: 'yaml', readOnly: true });

$('block-form').addEventListener('input', () => changed());
select('f-format').addEventListener('change', () => {
  fillOptions(select('f-mode'), modeOptions());
  bodyEditor.setLanguage(select('f-format').value);
  syncPlacementFields();
  changed();
});
select('f-mode').addEventListener('change', () => {
  syncPlacementFields();
  changed();
});
select('preview-context').addEventListener('change', () => refreshPreview());
$('save-btn').addEventListener('click', () => save());
$('submit-btn').addEventListener('click', () => act('submit'));
$('publish-btn').addEventListener('click', () => act('publish'));
$('request-changes-btn').addEventListener('click', () => act('request-changes'));
$('new-version-btn').addEventListener('click', () => act('new-version'));
window.addEventListener('beforeunload', (e) => {
  if (dirty && editable()) e.preventDefault();
});

async function main(): Promise<void> {
  const id = idFromURL();
  try {
    const [m, all, existing] = await Promise.all([fetchMe(), listBlocks(), id ? getBlock(id) : Promise.resolve(null)]);
    me = m;
    block = existing;
    contexts = all.filter((b) => b.status === 'published' && (b.placement.mode === 'document' || b.placement.mode === 'append'));
  } catch (err) {
    showErrors(`Could not load the block: ${(err as Error).message}`);
    return;
  }
  fillForm(block ?? {
    slug: '', name: '', description: '', category: 'kubernetes', format: 'k8s-yaml', body: NEW_BODY,
    placement: { mode: 'document' }, requires: [], parametersSchema: { properties: {}, required: [] },
  });
  renderHeader();
  bindVersionAdmin('block', () => block, (m) => showErrors(m), () => window.location.reload());
  changed();
  dirty = false;
  $<HTMLFieldSetElement>('block-fields').disabled = false; // disabled until loaded, so early typing isn't overwritten
  $('block-form').dataset.ready = 'true';
  $('save-status').textContent = block ? `Last saved ${new Date(block.updatedAt).toLocaleString()}` : '';
}

main();
