// Monaco (the VS Code editor component), loaded only by the template builder
// pages. Language grammars are registered lazily by Monaco itself.
// editor.main registers the editor features and language grammars (no types);
// editor.api is the same module instance, with types.
import 'monaco-editor/editor/editor.main';
import * as monaco from 'monaco-editor/editor/editor.api';
import EditorWorker from 'monaco-editor/editor/editor.worker.start?worker';
import type { Format } from './catalog';

// The builder only needs Monaco's core worker (no JSON/TS language services).
(self as unknown as { MonacoEnvironment: unknown }).MonacoEnvironment = {
  getWorker: () => new EditorWorker(),
};

export function languageFor(format: Format | string): string {
  return format === 'hcl' ? 'hcl' : 'yaml'; // JSON is valid YAML for highlighting purposes
}

const themeName = () => (document.documentElement.dataset.theme === 'light' ? 'vs' : 'vs-dark');

export interface Editor {
  getValue(): string;
  setValue(value: string): void;
  setLanguage(format: Format | string): void;
  /** Marks problem lines (1-based) with messages; pass [] to clear. */
  setProblems(problems: { line: number; message: string }[]): void;
  focus(): void;
  dispose(): void;
}

export function createEditor(
  container: HTMLElement,
  opts: { value: string; format: Format | string; readOnly?: boolean; onChange?: (value: string) => void }
): Editor {
  const model = monaco.editor.createModel(opts.value, languageFor(opts.format));
  const editor = monaco.editor.create(container, {
    model,
    readOnly: opts.readOnly ?? false,
    theme: themeName(),
    automaticLayout: true,
    minimap: { enabled: false },
    scrollBeyondLastLine: false,
    fontSize: 13,
    tabSize: 2,
    insertSpaces: true,
    renderWhitespace: 'boundary',
    fixedOverflowWidgets: true,
  });
  if (opts.onChange) {
    const onChange = opts.onChange;
    model.onDidChangeContent(() => onChange(model.getValue()));
  }
  // Follow the portal's light/dark toggle.
  const observer = new MutationObserver(() => monaco.editor.setTheme(themeName()));
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });

  return {
    getValue: () => model.getValue(),
    setValue: (value) => {
      if (value !== model.getValue()) model.setValue(value);
    },
    setLanguage: (format) => monaco.editor.setModelLanguage(model, languageFor(format)),
    setProblems: (problems) =>
      monaco.editor.setModelMarkers(
        model,
        'kintsugi',
        problems.map((p) => ({
          severity: monaco.MarkerSeverity.Error,
          message: p.message,
          startLineNumber: p.line,
          endLineNumber: p.line,
          startColumn: 1,
          endColumn: model.getLineMaxColumn(Math.min(Math.max(p.line, 1), model.getLineCount())),
        }))
      ),
    focus: () => editor.focus(),
    dispose: () => {
      observer.disconnect();
      editor.dispose();
      model.dispose();
    },
  };
}

/** Extracts "line N" from a server problem message, if present. */
export function problemLine(message: string): number | null {
  const m = /\bline (\d+)\b/.exec(message);
  return m ? Number(m[1]) : null;
}
