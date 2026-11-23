// Parameter forms (generated from a schema) and the schema editor.
// Built with DOM APIs: labels and descriptions come from user-authored schemas.
import type { Param, Schema } from './catalog';

type Values = Record<string, unknown>;

function el<K extends keyof HTMLElementTagNameMap>(tag: K, props: Record<string, unknown> = {}, ...children: (Node | string)[]): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  Object.assign(node, props);
  node.append(...children);
  return node;
}

/** Parameter names in display order: required first, then alphabetical. */
export function orderedParams(schema: Schema): [string, Param][] {
  const required = new Set(schema.required ?? []);
  return Object.entries(schema.properties ?? {}).sort(([a], [b]) => {
    const ra = required.has(a) ? 0 : 1;
    const rb = required.has(b) ? 0 : 1;
    return ra - rb || a.localeCompare(b);
  });
}

/**
 * Renders a form for the schema into container. onChange receives the
 * entered values (empty inputs are omitted so server defaults apply).
 */
export function renderParamsForm(container: HTMLElement, schema: Schema, values: Values, onChange: (values: Values) => void): void {
  const current: Values = { ...values };
  const required = new Set(schema.required ?? []);
  const fields = orderedParams(schema).map(([name, p]) => {
    const id = `param-${name}`;
    let input: HTMLInputElement | HTMLSelectElement;
    if (p.enum?.length) {
      input = el('select', { id });
      if (!required.has(name)) input.append(el('option', { value: '', textContent: p.default !== undefined ? `(default: ${p.default})` : '—' }));
      for (const option of p.enum) input.append(el('option', { value: String(option), textContent: String(option) }));
      input.value = current[name] !== undefined ? String(current[name]) : '';
    } else if (p.type === 'boolean') {
      input = el('input', { id, type: 'checkbox' });
      input.checked = Boolean(current[name] ?? p.default);
    } else {
      input = el('input', { id, type: p.type === 'string' ? 'text' : 'number', className: 'mono', spellcheck: false });
      if (p.type === 'integer') input.step = '1';
      if (p.minimum !== undefined) input.min = String(p.minimum);
      if (p.maximum !== undefined) input.max = String(p.maximum);
      if (p.default !== undefined) input.placeholder = String(p.default);
      input.value = current[name] !== undefined ? String(current[name]) : '';
    }
    input.dataset.param = name;
    const update = () => {
      if (input instanceof HTMLInputElement && input.type === 'checkbox') current[name] = input.checked;
      else if (input.value === '') delete current[name];
      else current[name] = input.value;
      onChange({ ...current });
    };
    input.addEventListener('input', update);
    input.addEventListener('change', update);

    const label = el('span', { className: 'muted' }, `${p.title || name}${required.has(name) ? ' *' : ''}`);
    const help = p.description ? el('small', { className: 'muted meta' }, p.description) : '';
    const error = el('small', { className: 'form-error', hidden: true });
    error.dataset.paramError = name;
    return el('label', { className: 'field' }, label, input, help, error);
  });
  container.replaceChildren(...(fields.length ? fields : [el('p', { className: 'muted' }, 'This template has no parameters.')]));
}

/** Shows parameter problems from the server next to their inputs; returns problems without an input. */
export function showParamErrors(container: HTMLElement, problems: { param?: string; message: string }[]): string[] {
  const unmatched: string[] = [];
  container.querySelectorAll<HTMLElement>('[data-param-error]').forEach((e) => {
    e.hidden = true;
    e.textContent = '';
  });
  for (const p of problems) {
    const target = p.param ? container.querySelector<HTMLElement>(`[data-param-error="${CSS.escape(p.param)}"]`) : null;
    if (target) {
      target.textContent = p.message;
      target.hidden = false;
    } else {
      unmatched.push(p.message);
    }
  }
  return unmatched;
}

// ---- Schema editor ----------------------------------------------------------------

interface Row {
  name: string;
  type: Param['type'];
  title: string;
  def: string;
  constraint: string; // pattern for strings, "min..max" for numbers, comma list when enum
  isEnum: boolean;
  required: boolean;
}

function toRows(schema: Schema): Row[] {
  const required = new Set(schema.required ?? []);
  return orderedParams(schema).map(([name, p]) => ({
    name,
    type: p.type,
    title: p.title ?? '',
    def: p.default === undefined ? '' : String(p.default),
    isEnum: Boolean(p.enum?.length),
    constraint: p.enum?.length
      ? p.enum.join(', ')
      : p.type === 'string'
        ? (p.pattern ?? '')
        : p.minimum !== undefined || p.maximum !== undefined
          ? `${p.minimum ?? ''}..${p.maximum ?? ''}`
          : '',
    required: required.has(name),
  }));
}

function toSchema(rows: Row[], previous: Schema): Schema {
  const properties: Record<string, Param> = {};
  const required: string[] = [];
  for (const r of rows) {
    if (!r.name) continue;
    const kept = previous.properties?.[r.name]; // keep fields the table doesn't edit (description, lengths)
    const p: Param = { type: r.type };
    if (kept?.description) p.description = kept.description;
    if (r.title) p.title = r.title;
    if (r.def !== '') p.default = r.type === 'string' ? r.def : r.type === 'boolean' ? r.def === 'true' : Number(r.def);
    if (r.isEnum) {
      p.enum = r.constraint.split(',').map((s) => s.trim()).filter(Boolean).map((s) => (r.type === 'string' ? s : Number(s)));
    } else if (r.type === 'string' && r.constraint) {
      p.pattern = r.constraint;
    } else if ((r.type === 'integer' || r.type === 'number') && r.constraint.includes('..')) {
      const [min, max] = r.constraint.split('..');
      if (min !== '') p.minimum = Number(min);
      if (max !== '') p.maximum = Number(max);
    }
    properties[r.name] = p;
    if (r.required) required.push(r.name);
  }
  return { properties, required };
}

/**
 * Editable table of parameters. onChange receives the updated schema.
 * Disabled (read-only) when readOnly is set.
 */
export function renderSchemaEditor(container: HTMLElement, schema: Schema, onChange: (schema: Schema) => void, readOnly = false): void {
  let rows = toRows(schema);
  const emit = () => onChange(toSchema(rows, schema));

  const draw = () => {
    const header = el('tr', {}, ...['Name', 'Type', 'Label', 'Default', 'Pattern / range / options', 'Options?', 'Required', ''].map((h) => el('th', {}, h)));
    const body = rows.map((r, i) => {
      const text = (key: 'name' | 'title' | 'def' | 'constraint', placeholder: string) => {
        const input = el('input', { value: r[key], placeholder, disabled: readOnly, className: key === 'title' ? '' : 'mono', spellcheck: false });
        input.addEventListener('input', () => {
          r[key] = input.value;
          emit();
        });
        return el('td', {}, input);
      };
      const type = el('select', { disabled: readOnly });
      for (const t of ['string', 'integer', 'number', 'boolean']) type.append(el('option', { value: t, textContent: t }));
      type.value = r.type;
      type.addEventListener('change', () => {
        r.type = type.value as Param['type'];
        emit();
      });
      const check = (key: 'isEnum' | 'required') => {
        const box = el('input', { type: 'checkbox', checked: r[key], disabled: readOnly });
        box.addEventListener('change', () => {
          r[key] = box.checked;
          emit();
        });
        return el('td', {}, box);
      };
      const remove = el('button', { type: 'button', className: 'btn-ceramic btn-subtle', textContent: '✕', disabled: readOnly, title: 'Remove parameter' });
      remove.addEventListener('click', () => {
        rows = rows.filter((_, j) => j !== i);
        draw();
        emit();
      });
      return el('tr', {}, text('name', 'name'), el('td', {}, type), text('title', 'Label'), text('def', 'default'),
        text('constraint', r.type === 'string' ? '^[a-z]+$ or a,b,c' : '1..10'), check('isEnum'), check('required'), el('td', {}, remove));
    });
    const add = el('button', { type: 'button', className: 'btn-ceramic btn-subtle', textContent: '+ Add parameter', disabled: readOnly });
    add.addEventListener('click', () => {
      rows.push({ name: '', type: 'string', title: '', def: '', constraint: '', isEnum: false, required: false });
      draw();
    });
    container.replaceChildren(el('div', { className: 'table-wrap' }, el('table', { className: 'schema-table' }, el('thead', {}, header), el('tbody', {}, ...body))), add);
  };
  draw();
}
