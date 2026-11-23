// portal/ui/src/scripts/template-use.ts — fill in a published template's
// parameters and preview the generated files with their policy check.
import { getTemplate, idFromURL, preview, type Template } from '../lib/catalog';
import { renderParamsForm, showParamErrors } from '../lib/params';
import { createPreviewPane, debounce } from '../lib/preview';

const byId = (id: string) => document.getElementById(id)!;

function showError(message: string): void {
  const e = byId('use-error');
  e.textContent = message;
  e.hidden = false;
}

async function main(): Promise<void> {
  const id = idFromURL();
  if (!id) return showError('No template selected. Pick one from the template list.');
  let template: Template;
  try {
    template = await getTemplate(id);
  } catch (err) {
    return showError(`Could not load the template: ${(err as Error).message}`);
  }
  byId('use-title').textContent = `${template.name} · v${template.version}`;
  byId('use-description').textContent = template.description;

  const pane = createPreviewPane({ tabs: 'file-tabs', editor: 'preview-editor', path: 'file-path', copy: 'copy-file-btn', policy: 'policy-panel' });
  const form = byId('params-form');
  const problemsEl = byId('params-problems');

  const refresh = debounce(async (values: Record<string, unknown>) => {
    const r = await preview({ templateId: template.id, values });
    if (!r.ok) return showError(r.error);
    const other = showParamErrors(form, r.data.problems);
    problemsEl.textContent = other.join(' · ');
    problemsEl.hidden = other.length === 0;
    pane.show(r.data);
  });

  // Start from the template's example values so the preview isn't empty.
  const initial = { ...template.exampleValues };
  renderParamsForm(form, template.parametersSchema, initial, refresh);
  refresh(initial);
}

main();
