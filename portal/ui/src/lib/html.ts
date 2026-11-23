// Safe HTML templating for innerHTML rendering.
//
// Everything interpolated into an html`...` template is HTML-escaped, except
// values that are themselves html`...` results (SafeHtml). Arrays are rendered
// item by item, so `items.map((x) => html`<li>${x}</li>`)` works directly.
//
//   setHtml(tbody, rows.map((r) => html`<tr><td>${r.name}</td></tr>`));

const ESCAPES: Record<string, string> = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
};

export function escapeHtml(value: unknown): string {
  return String(value).replace(/[&<>"']/g, (ch) => ESCAPES[ch]);
}

export class SafeHtml {
  readonly value: string;
  constructor(value: string) {
    this.value = value;
  }
}

export type HtmlValue = SafeHtml | string | number | boolean | null | undefined | readonly HtmlValue[];

function renderValue(value: HtmlValue): string {
  if (value === null || value === undefined || value === false) return '';
  if (value instanceof SafeHtml) return value.value;
  if (Array.isArray(value)) return value.map(renderValue).join('');
  return escapeHtml(value);
}

export function html(strings: TemplateStringsArray, ...values: HtmlValue[]): SafeHtml {
  let out = strings[0];
  values.forEach((value, i) => {
    out += renderValue(value) + strings[i + 1];
  });
  return new SafeHtml(out);
}

/** Joins rendered items with an (escaped) separator, e.g. joinHtml(keys, ', '). */
export function joinHtml(items: readonly HtmlValue[], separator: string): SafeHtml {
  return new SafeHtml(items.map(renderValue).join(escapeHtml(separator)));
}

export function setHtml(el: Element, content: HtmlValue): void {
  el.innerHTML = renderValue(content);
}
