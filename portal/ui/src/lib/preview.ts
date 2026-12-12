// Shared preview pane: file tabs, a read-only editor and the policy panel.
// Used by the "use template" page and the composer.
import type { PreviewResult } from './catalog';
import { createEditor, type Editor } from './editor';
import { html, setHtml } from './html';
import { findingTone, pill } from './status';

export interface PreviewPane {
  show(result: PreviewResult): void;
  /** Path of the file currently shown, if any. */
  currentPath(): string | null;
  select(path: string): void;
}

export function createPreviewPane(ids: { tabs: string; editor: string; path: string; copy: string; policy: string }): PreviewPane {
  const byId = (id: string) => document.getElementById(id)!;
  const editor: Editor = createEditor(byId(ids.editor), { value: '', format: 'yaml', readOnly: true });
  let result: PreviewResult | null = null;
  let selected: string | null = null;

  const render = () => {
    const files = result?.files ?? [];
    if (!files.some((f) => f.path === selected)) selected = files[0]?.path ?? null;
    setHtml(
      byId(ids.tabs),
      files.map(
        (f) => html`<button type="button" role="tab" class="btn-ceramic ${f.path === selected ? '' : 'btn-subtle'}"
          aria-selected="${String(f.path === selected)}" data-file="${f.path}">${f.path.split('/').pop() ?? f.path}</button>`
      )
    );
    const file = files.find((f) => f.path === selected);
    byId(ids.path).textContent = file?.path ?? (result?.problems.length ? 'Fix the problems to see the generated files.' : '');
    // Nothing generated: no empty editor, the problems are above it.
    byId(ids.editor).hidden = byId(ids.copy).hidden = !file;
    editor.setLanguage(file?.format ?? 'yaml');
    editor.setValue(file?.content ?? '');
    renderPolicy();
  };

  const renderPolicy = () => {
    const policy = result?.policy;
    if (!policy) {
      setHtml(byId(ids.policy), '');
      return;
    }
    const findings = policy.findings ?? [];
    const issues = findings.filter((f) => f.status !== 'pass');
    const passing = findings.length - issues.length;
    setHtml(
      byId(ids.policy),
      html`
        <div class="btn-row">
          <strong>Policy</strong>
          ${pill(`${passing} passing`, 'ok')}
          ${issues.length ? pill(`${issues.length} to review`, policy.exitCode ? 'fail' : 'warn') : ''}
        </div>
        ${issues.length
          ? html`<ul class="policy-list">${issues.map(
              (f) => html`<li>${pill(f.status, findingTone(f.status))} <code class="break-all">${f.resourceName}</code>
                ${f.missingKeys.length ? html` missing <code>${f.missingKeys.join(', ')}</code>` : ''}
                ${typeof f.details?.reason === 'string' ? html`<span class="muted"> — ${f.details.reason}</span>` : ''}</li>`
            )}</ul>`
          : ''}
      `
    );
  };

  byId(ids.tabs).addEventListener('click', (e) => {
    const tab = (e.target as HTMLElement).closest<HTMLButtonElement>('button[data-file]');
    if (tab?.dataset.file) {
      selected = tab.dataset.file;
      render();
    }
  });
  byId(ids.copy).addEventListener('click', async (e) => {
    const btn = e.currentTarget as HTMLButtonElement;
    const file = result?.files.find((f) => f.path === selected);
    if (!file) return;
    await navigator.clipboard.writeText(file.content);
    btn.textContent = '✓ Copied';
    setTimeout(() => (btn.textContent = 'Copy'), 1500);
  });

  return {
    show: (r) => {
      result = r;
      render();
    },
    currentPath: () => selected,
    select: (path) => {
      selected = path;
      render();
    },
  };
}

/** Calls fn at most once per `ms` after the last call (for live previews while typing). */
export function debounce<A extends unknown[]>(fn: (...args: A) => void, ms = 350): (...args: A) => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return (...args: A) => {
    clearTimeout(timer);
    timer = setTimeout(() => fn(...args), ms);
  };
}
