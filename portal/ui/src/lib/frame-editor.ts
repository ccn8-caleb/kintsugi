// The template editor: a file's text, with a labelled frame around what each
// block added. Monaco where there's a keyboard; plain text fields, one per
// stretch of text, on touch screens, which Monaco doesn't support.
import * as monaco from 'monaco-editor/editor/editor.api';
import type { Frame, TextFile } from './catalog';
import { languageFor, themeName } from './editor';
import { depthOf, fromParts, isEdited, tidy, toParts, type Part } from './frames';
import { html, setHtml } from './html';

export type FrameAction = 'original' | 'above' | 'unframe' | 'delete';

export interface FrameEditorOptions {
  /** Typing: the file's new text and frames. */
  onChange(change: Pick<TextFile, 'text' | 'frames'>): void;
  onAction(action: FrameAction, index: number): void;
  /** A newer published version of the frame's block, if there is one. */
  newest(frame: Frame): number | undefined;
}

export interface FrameEditor {
  /** Shows a file. reveal: the line (0-based) to go to. */
  show(file: TextFile, readOnly: boolean, reveal?: number): void;
  setProblems(problems: { line: number; message: string }[]): void;
  focus(): void;
}

const PLACEHOLDER = /\{\{%.*?%\}\}/g;

/** The bar on top of a frame: the block's name, and what can be done with it. */
function header(file: TextFile, i: number, readOnly: boolean, opts: FrameEditorOptions, menu: boolean): HTMLElement {
  const f = file.frames[i];
  const edited = isEdited(file.text, file.frames, i);
  const newest = opts.newest(f);
  const el = document.createElement('div');
  el.className = `frame-head frame-d${Math.min(depthOf(file.frames, i), 2)}`;
  el.setAttribute('role', 'group');
  el.setAttribute('aria-label', `Block: ${f.name}`);
  const button = (action: FrameAction, label: string, title: string) =>
    html`<button type="button" class="btn-ceramic btn-subtle" data-frame-action="${action}" title="${title}">${label}</button>`;
  const actions = html`
    ${edited ? button('original', 'Show original', 'What changed since the block was added') : ''}
    ${readOnly
      ? ''
      : html`${button('above', 'Line above', 'Add an empty line above this block, outside its frame')}
          ${button('unframe', 'Remove frame', 'Keep the text, and forget it came from this block')}
          ${button('delete', menu ? 'Delete block' : '✕', 'Delete the block and its text')}`}`;
  setHtml(
    el,
    html`<strong>${f.name}</strong><span class="muted meta">v${f.version}${newest ? ` · v${newest} available` : ''}</span>
      ${edited ? html`<span class="pill">edited</span>` : ''}
      <span class="grow"></span>
      ${readOnly && !edited ? '' : menu ? html`<button type="button" class="btn-ceramic btn-subtle frame-more" aria-label="Actions for ${f.name}" aria-expanded="false">⋯</button><div class="frame-actions" hidden>${actions}</div>` : actions}`
  );
  el.addEventListener('click', (e) => {
    const more = (e.target as HTMLElement).closest('.frame-more');
    if (more) {
      const list = el.querySelector<HTMLElement>('.frame-actions')!;
      list.hidden = !list.hidden;
      more.setAttribute('aria-expanded', String(!list.hidden));
    }
    const action = (e.target as HTMLElement).closest<HTMLElement>('[data-frame-action]')?.dataset.frameAction;
    if (action) opts.onAction(action as FrameAction, i);
  });
  return el;
}

const HEAD_PX = 32;

export function createFrameEditor(container: HTMLElement, opts: FrameEditorOptions): FrameEditor {

  const model = monaco.editor.createModel('', 'yaml');
  model.setEOL(monaco.editor.EndOfLineSequence.LF);
  const editor = monaco.editor.create(container, {
    model,
    theme: themeName(),
    ariaLabel: 'Template text',
    automaticLayout: true,
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    scrollbar: { vertical: 'hidden', alwaysConsumeMouseWheel: false },
    overviewRulerLanes: 0,
    folding: false,
    stickyScroll: { enabled: false },
    dropIntoEditor: { enabled: false },
    fontSize: 13,
    lineHeight: 20,
    tabSize: 2,
    insertSpaces: true,
    detectIndentation: false,
    renderWhitespace: 'boundary',
    renderLineHighlight: 'none',
    fixedOverflowWidgets: true,
    wordBasedSuggestions: 'off',
  });
  new MutationObserver(() => monaco.editor.setTheme(themeName())).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
  // As tall as the text: the page scrolls, not a box inside it.
  editor.onDidContentSizeChange((e) => {
    if (e.contentHeightChanged) container.style.height = `${Math.max(240, e.contentHeight)}px`;
  });

  let file: TextFile = { path: '', format: 'yaml', text: '', frames: [] };
  let readOnly = false;
  let quiet = false;
  // Monaco moves these with the text as it's edited; typing at either end stays inside.
  const tracked = editor.createDecorationsCollection();
  const drawn = editor.createDecorationsCollection();
  let zones: string[] = [];
  let heads: { widget: monaco.editor.IOverlayWidget; node: HTMLElement }[] = [];
  let headsKey = '';

  const track = () =>
    tracked.set(
      file.frames.map((f) => ({
        range: new monaco.Range(f.start + 1, 1, f.end, model.getLineMaxColumn(Math.min(f.end, model.getLineCount()))),
        options: { stickiness: monaco.editor.TrackedRangeStickiness.AlwaysGrowsWhenTypingAtEdges },
      }))
    );

  /** Too narrow for a block's name beside its buttons: they go in a menu. */
  const narrow = () => editor.getLayoutInfo().width < 640;

  const draw = () => {
    const decorations: monaco.editor.IModelDeltaDecoration[] = [];
    file.frames.forEach((f, i) => {
      const cls = `frame-line frame-d${Math.min(depthOf(file.frames, i), 2)}`;
      decorations.push({ range: new monaco.Range(f.start + 1, 1, f.end, 1), options: { isWholeLine: true, className: cls, marginClassName: cls } });
      decorations.push({ range: new monaco.Range(f.end, 1, f.end, 1), options: { isWholeLine: true, className: `${cls} frame-last`, marginClassName: `${cls} frame-last` } });
    });
    for (let n = 1; n <= model.getLineCount(); n++) {
      for (const m of model.getLineContent(n).matchAll(PLACEHOLDER)) {
        decorations.push({ range: new monaco.Range(n, m.index + 1, n, m.index + m[0].length + 1), options: { inlineClassName: 'tpl-placeholder' } });
      }
    }
    drawn.set(decorations);

    // The bars only when they change: replacing them on every key would flicker.
    const key = JSON.stringify([readOnly, narrow(), file.frames.map((f, i) => [f.slug, f.version, f.start, f.end, isEdited(file.text, file.frames, i), opts.newest(f)])]);
    if (key === headsKey) return;
    headsKey = key;
    for (const h of heads) editor.removeOverlayWidget(h.widget);
    heads = [];
    editor.changeViewZones((accessor) => {
      zones.forEach((z) => accessor.removeZone(z));
      zones = file.frames.map((f, i) => {
        const node = header(file, i, readOnly, opts, narrow());
        const widget = { getId: () => `frame-${i}`, getDomNode: () => node, getPosition: () => null };
        editor.addOverlayWidget(widget);
        heads.push({ widget, node });
        return accessor.addZone({
          afterLineNumber: f.start,
          heightInPx: HEAD_PX,
          ordinal: i,
          domNode: document.createElement('div'),
          onDomNodeTop: (top) => (node.style.top = `${top}px`),
        });
      });
    });
  };
  editor.onDidLayoutChange(draw);

  model.onDidChangeContent(() => {
    if (quiet) return;
    const text = model.getValue();
    const frames: Frame[] = [];
    tracked.getRanges().forEach((range, i) => {
      // Everything in it was deleted: the frame stays on the empty line, if there is one.
      if (range.isEmpty() && model.getLineLength(range.startLineNumber) > 0) return;
      frames.push({ ...file.frames[i], start: range.startLineNumber - 1, end: range.endLineNumber });
    });
    const next = tidy(frames, model.getLineCount());
    const closed = next.some((f) => f.end === model.getLineCount()) ? `${text}\n` : text;
    const same = next.length === file.frames.length;
    file = { ...file, text: closed, frames: next };
    if (closed !== text) {
      // A line to type on after the last block.
      queueMicrotask(() => {
        if (model.getValue() !== text) return;
        const line = model.getLineCount();
        const at = model.getLineMaxColumn(line);
        quiet = true;
        model.applyEdits([{ range: new monaco.Range(line, at, line, at), text: '\n' }]);
        quiet = false;
        track();
      });
    }
    if (!same) track();
    draw();
    opts.onChange({ text: closed, frames: next });
  });

  return {
    show(next, ro, reveal) {
      const changedText = next.text !== model.getValue();
      file = { ...next, frames: next.frames };
      readOnly = ro;
      editor.updateOptions({ readOnly: ro, domReadOnly: ro });
      monaco.editor.setModelLanguage(model, languageFor(next.format));
      if (changedText) {
        const cursor = editor.getPosition();
        quiet = true;
        model.setValue(next.text);
        quiet = false;
        if (cursor) editor.setPosition(model.validatePosition(cursor));
      }
      track();
      draw();
      if (reveal !== undefined) {
        const line = Math.min(reveal + 1, model.getLineCount());
        editor.setPosition({ lineNumber: line, column: model.getLineMaxColumn(line) });
        // After the new height is laid out.
        requestAnimationFrame(() => {
          const top = container.getBoundingClientRect().top + editor.getTopForLineNumber(line);
          if (top < 160 || top > window.innerHeight - 80) window.scrollBy({ top: top - window.innerHeight / 3 });
        });
      }
    },
    setProblems: (problems) =>
      monaco.editor.setModelMarkers(
        model,
        'kintsugi',
        problems
          .filter((p) => p.line <= model.getLineCount())
          .map((p) => ({ severity: monaco.MarkerSeverity.Error, message: p.message, startLineNumber: p.line, endLineNumber: p.line, startColumn: 1, endColumn: model.getLineMaxColumn(p.line) }))
      ),
    focus: () => editor.focus(),
  };
}

/** The same, made of text areas: one per stretch of text between frames. */
export function createFrameFields(container: HTMLElement, opts: FrameEditorOptions): FrameEditor {
  container.classList.add('frame-fields');
  new ResizeObserver(() => container.style.setProperty('--pane-width', `${container.clientWidth - 4}px`)).observe(container);
  let file: TextFile = { path: '', format: 'yaml', text: '', frames: [] };
  let readOnly = false;
  let parts: Part[] = [];

  const highlight = (text: string) =>
    html`${text.split(/(\{\{%.*?%\}\})/).map((s, i) => (i % 2 ? html`<span class="tpl-placeholder">${s}</span>` : s))}${'\n'}`;

  const number = () => {
    let n = 1;
    container.querySelectorAll<HTMLElement>('.seg').forEach((seg) => {
      const area = seg.querySelector('textarea')!;
      const rows = area.value.split('\n').length;
      area.rows = rows;
      seg.querySelector('.seg-numbers')!.textContent = Array.from({ length: rows }, (_, i) => n + i).join('\n');
      n += rows;
    });
  };

  const changed = () => {
    const next = fromParts(parts);
    const before = file.frames.map((_, i) => isEdited(file.text, file.frames, i)).join();
    file = { ...file, ...next };
    opts.onChange(next);
    // A block became "edited", or is as added again: its bar says so.
    if (before !== file.frames.map((_, i) => isEdited(file.text, file.frames, i)).join()) {
      container.querySelectorAll<HTMLElement>('.frame-head').forEach((h, i) => h.replaceWith(header(file, i, readOnly, opts, true)));
    }
  };

  const field = (part: { text: string }, list: Part[], label: string) => {
    const seg = document.createElement('div');
    seg.className = 'seg';
    const area = document.createElement('textarea');
    Object.assign(area, { value: part.text, readOnly, spellcheck: false, autocapitalize: 'none', wrap: 'off' });
    area.setAttribute('aria-label', label);
    const colors = document.createElement('pre');
    colors.setAttribute('aria-hidden', 'true');
    setHtml(colors, highlight(part.text));
    area.addEventListener('input', () => {
      part.text = area.value;
      if (!list.includes(part)) list.push(part); // the empty last line, now with text
      setHtml(colors, highlight(part.text));
      number();
      changed();
    });
    area.addEventListener('keydown', (e) => {
      // Backspace in an empty stretch removes its line.
      if (e.key !== 'Backspace' || area.value !== '' || readOnly || !list.includes(part)) return;
      e.preventDefault();
      list.splice(list.indexOf(part), 1);
      changed();
      draw();
    });
    const code = document.createElement('div');
    code.className = 'seg-code';
    code.append(colors, area);
    const numbers = document.createElement('div');
    numbers.className = 'seg-numbers';
    numbers.setAttribute('aria-hidden', 'true');
    seg.append(numbers, code);
    return seg;
  };

  const draw = () => {
    let index = 0;
    const build = (list: Part[], label: string): HTMLElement[] =>
      list.map((p) => {
        if ('text' in p) return field(p, list, label);
        const box = document.createElement('div');
        const i = index++;
        box.className = `frame-box frame-d${Math.min(depthOf(file.frames, i), 2)}`;
        box.append(header(file, i, readOnly, opts, true), ...build(p.parts, `Text of ${p.frame.name}`));
        return box;
      });
    const inner = document.createElement('div');
    inner.className = 'frame-fields-inner';
    inner.append(...build(parts, 'Template text'));
    // Somewhere to type in an empty file, and after a block that ends it.
    const last = parts.at(-1);
    if (!readOnly && (!last || !('text' in last))) inner.append(field({ text: '' }, parts, 'Template text'));
    container.replaceChildren(inner);
    number();
  };

  return {
    show(next, ro, reveal) {
      file = next;
      readOnly = ro;
      parts = toParts(next);
      draw();
      if (reveal === undefined) return;
      let n = 0;
      for (const area of container.querySelectorAll('textarea')) {
        n += area.value.split('\n').length;
        if (n > reveal) {
          (area.closest('.frame-box') ?? area).scrollIntoView({ block: 'center' });
          return;
        }
      }
    },
    setProblems: () => {},
    focus: () => container.querySelector('textarea')?.focus(),
  };
}
