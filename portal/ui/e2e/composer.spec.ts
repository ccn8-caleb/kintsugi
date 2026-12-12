import { expect, test, type Page } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

// Tall enough that the palette and the text are on screen together: Playwright
// scrolls to the drop target after pressing on the source, and a page that
// scrolls under the cursor would start the drag from a different block.
test.use({ viewport: { width: 1600, height: 2000 } });

test('compose a template by drag and drop, then publish and use it', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  // Monaco only draws the lines on screen, so check full file contents from the
  // preview responses (the visible part is checked in the editor itself).
  let lastPreview: { files: { path: string; content: string }[]; problems: unknown[] } = { files: [], problems: [] };
  page.on('response', async (res) => {
    if (!res.url().endsWith('/api/v1/templates/preview') || !res.ok()) return;
    try {
      lastPreview = await res.json();
    } catch (err) {
      // Submitting reloads the page, and a preview answered just before that
      // has no body to read any more. The checks below only read previews from
      // before the reload, so that one doesn't matter; anything else does.
      if (!String(err).includes('No resource with given identifier found')) throw err;
    }
  });
  const previewed = (path: string) => lastPreview.files.find((f) => f.path === path)?.content ?? '';
  const slug = `composed-${Math.random().toString(36).slice(2, 7)}`;

  await page.goto('/templates');
  await page.click('#new-template-btn');
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
  await page.fill('#f-name', 'Composed web app');
  await page.fill('#f-slug', slug);
  await page.fill('#f-description', 'Built in the composer test');

  // Add an "image" template parameter (the composer starts with "app").
  await page.getByRole('tab', { name: 'Inputs' }).click();
  await page.click('#schema-editor button:has-text("Add parameter")');
  const row = page.locator('#schema-editor tbody tr').last();
  await row.locator('input').nth(0).fill('image');
  await row.locator('input[type=checkbox]').nth(1).check(); // required
  await page.fill('#examples-form #param-image', 'ghcr.io/acme/web:1.0.0');
  await expect(page.locator('#count-inputs')).toHaveText('2');
  // Back to the template: what was typed there is still there, saved or not.
  await page.getByRole('tab', { name: 'Template' }).click();
  await expect(page.locator('#f-name')).toHaveValue('Composed web app');

  // Drag the Deployment block onto the text: it asks for its settings, then its
  // text is there, with placeholders, in a frame.
  const text = page.locator('#template-text');
  const frames = text.locator('.frame-head');
  await page.locator('.palette-item', { hasText: 'Deployment (non-root)' }).dragTo(text);
  await expect(page.locator('#setting-name')).toHaveValue('{{% .app %}}');
  await expect(page.locator('#setting-image')).toHaveValue('{{% .image %}}');
  await page.screenshot({ path: 'test-results/screens/composer-add-block.png' });
  await page.click('#block-add-btn');
  await expect(frames).toHaveCount(1);
  await expect(text).toContainText('kind: Deployment');
  await expect(text).toContainText('image: {{% yamlString .image %}}');

  // Probes go inside the Deployment; the Service after it, with the "+" button.
  await page.locator('.palette-item', { hasText: 'liveness' }).dragTo(text);
  await page.click('#block-add-btn');
  await expect(frames).toHaveCount(2);
  await page.locator('.palette-item', { hasText: 'Service (ClusterIP)' }).locator('button[data-add-block]').click();
  await page.click('#block-add-btn');
  await expect(frames).toHaveCount(3);

  // A block keeps its frame however much it's edited.
  await expect(text.getByText('edited')).toHaveCount(0);
  await text.locator('.view-line', { hasText: 'kind: Deployment' }).click();
  await page.keyboard.press('End');
  await page.keyboard.type(' # ours');
  await expect(text.getByRole('group', { name: 'Block: Deployment (non-root)' })).toContainText('edited');
  await expect(text.getByText('edited')).toHaveCount(1);
  await text.getByRole('button', { name: 'Show original' }).click();
  await expect(page.locator('#original-diff .line-insert').first()).toBeVisible();
  await page.screenshot({ path: 'test-results/screens/composer-original.png' });
  await page.click('#original-close');

  // Typing in the path keeps focus while the preview refreshes.
  const pathInput = page.locator('#f-path');
  await pathInput.fill('');
  await pathInput.pressSequentially('gitops/apps/{{% .app %}}/app.yaml', { delay: 15 });
  await expect(pathInput).toBeFocused();
  await expect(pathInput).toHaveValue('gitops/apps/{{% .app %}}/app.yaml');

  // Live preview with the example values.
  await page.click('#dock-btn');
  await expect(page.locator('#file-path')).toHaveText('gitops/apps/demo/app.yaml');
  await expect(page.locator('#preview-editor')).toContainText('kind: Deployment');
  await expect.poll(() => previewed('gitops/apps/demo/app.yaml')).toContain('livenessProbe');
  expect(previewed('gitops/apps/demo/app.yaml')).toContain('kind: Service');
  expect(previewed('gitops/apps/demo/app.yaml')).toContain('kind: Deployment # ours');
  await expect(page.locator('#problems')).toBeHidden();
  await page.screenshot({ path: 'test-results/screens/composer.png', fullPage: true });
  // Beside the output there's less room: a block's actions go in a menu.
  await text.getByRole('button', { name: 'Actions for HTTP' }).click();
  await expect(text.getByRole('button', { name: 'Delete block' })).toHaveCount(1);
  await page.screenshot({ path: 'test-results/screens/composer-menu.png', fullPage: true });
  await page.click('#dock-btn');
  await page.evaluate(() => (document.documentElement.dataset.theme = 'dark'));
  await page.screenshot({ path: 'test-results/screens/composer-dark.png', fullPage: true });
  await page.evaluate(() => (document.documentElement.dataset.theme = 'light'));

  // Text that doesn't parse is marked where it is, and counted on the Output tab.
  await text.locator('.view-line', { hasText: 'kind: Service' }).click();
  await page.keyboard.press('End');
  await page.keyboard.type(': [');
  await expect(page.locator('#file-problems')).toContainText('line');
  await expect(page.locator('#count-output')).toHaveClass(/bad/);
  await page.keyboard.press('Control+z');
  await expect(page.locator('#file-problems')).toBeHidden();

  await page.click('#save-btn');
  await expect(page).toHaveURL(/\/templates\/edit\?id=/);
  await page.click('#submit-btn');
  await expect(page.locator('#tpl-status')).toContainText('in review');
  await page.click('#publish-btn');
  await expect(page.locator('#tpl-status')).toContainText('published');
  await page.screenshot({ path: 'test-results/screens/composer-published.png', fullPage: true });

  await page.click('#use-link');
  await expect(page).toHaveURL(/\/templates\/use\?id=/);
  await page.fill('#param-app', 'shop');
  await expect(page.locator('#file-path')).toHaveText('gitops/apps/shop/app.yaml');
  noErrors();
});

/** A template made through the API as text, open in the builder. */
async function openText(page: Page, files: { path: string; format: string; text: string }[]): Promise<string> {
  const data = {
    slug: `text-${Math.random().toString(36).slice(2, 8)}`,
    name: 'Text test',
    description: '',
    parametersSchema: { properties: { app: { type: 'string' } }, required: ['app'] },
    composition: { files: files.map((f) => ({ ...f, frames: [] })) },
    exampleValues: { app: 'demo' },
  };
  const created = await page.request.post('/api/v1/templates', { data });
  expect(created.ok(), await created.text()).toBeTruthy();
  const { id } = await created.json();
  await page.goto(`/templates/edit?id=${id}`);
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
  return id;
}

const addBlock = async (page: Page, name: string) => {
  await page.locator('.palette-item', { hasText: name }).locator('button[data-add-block]').click();
};

test('a block of another format gets a file of its own', async ({ page }) => {
  await signIn(page);
  await openText(page, [{ path: '{{% .app %}}.yaml', format: 'k8s-yaml', text: 'kind: ConfigMap\n' }]);
  await addBlock(page, 'S3 bucket');
  await expect(page.locator('#block-about')).toContainText('new file');
  for (const input of await page.locator('#block-fields input[required]').all()) if (!(await input.inputValue())) await input.fill('logs');
  await page.click('#block-add-btn');
  await expect(page.locator('#template-files [data-file-tab]')).toHaveCount(2);
  await expect(page.locator('#f-format')).toHaveValue('hcl');
  await expect(page.locator('#f-path')).toHaveValue(/\.tf$/);
  await page.locator('[data-file-tab="0"]').click();
  await expect(page.locator('#template-text')).toContainText('kind: ConfigMap');
  await expect(page.locator('.frame-head')).toHaveCount(0);
});

test('adding a block: what it needs is said next to the setting, or becomes an input', async ({ page }) => {
  const noErrors = watchForErrors(page, [/422/]);
  await signIn(page);
  await page.goto('/templates/edit');
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
  await addBlock(page, 'Deployment (non-root)');
  await expect(page.locator('#setting-image')).toBeFocused();
  await page.click('#block-add-btn');
  await expect(page.locator('#setting-image-error')).toBeVisible();
  await expect(page.locator('#setting-image')).toBeFocused();
  await page.locator('[data-set="image"]', { hasText: 'Ask for it' }).click();
  await page.click('#block-add-btn');
  await expect(page.locator('#block-dialog')).toBeHidden();
  await expect(page.locator('#file-note')).toContainText('now asks for image');
  await expect(page.locator('#count-inputs')).toHaveText('2');
  await expect(page.locator('.frame-head')).toHaveCount(1);
  // One step: the input goes with the block.
  await page.getByRole('button', { name: 'Undo' }).click();
  await expect(page.locator('.frame-head')).toHaveCount(0);
  await expect(page.locator('#count-inputs')).toHaveText('1');
  noErrors();
});

test('frames: own text around blocks, removing a frame keeps the text, deleting a block takes it', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const id = await openText(page, [{ path: '{{% .app %}}.yaml', format: 'k8s-yaml', text: '' }]);
  const saved = async () => {
    await page.keyboard.press('Control+s');
    await expect(page.locator('#save-status')).toContainText('Saved');
    return (await (await page.request.get(`/api/v1/templates/${id}`)).json()).composition.files[0] as { text: string; frames: { start: number; end: number; original: string }[] };
  };
  const heads = page.locator('.frame-head');
  await addBlock(page, 'Service (ClusterIP)');
  await page.click('#block-add-btn');
  await expect(heads).toHaveCount(1);

  // Above the block, outside its frame; and below it, on the last line.
  await heads.getByRole('button', { name: 'Line above' }).click();
  await page.keyboard.type('# Ask in #platform first.');
  await page.keyboard.press('Control+End');
  await page.keyboard.type('# The end');
  let file = await saved();
  const lines = file.text.trimEnd().split('\n');
  expect(lines[0]).toBe('# Ask in #platform first.');
  expect(lines.at(-1)).toBe('# The end');
  expect(file.frames).toHaveLength(1);
  expect([file.frames[0].start, file.frames[0].end]).toEqual([1, lines.length - 1]);
  await expect(heads).not.toContainText('edited');

  // Lines added inside belong to the block.
  await page.locator('.view-line', { hasText: 'kind: Service' }).click();
  await page.keyboard.press('End');
  await page.keyboard.press('Enter');
  await page.keyboard.type('# changed here');
  await expect(heads).toContainText('edited');
  const end = file.frames[0].end;
  file = await saved();
  expect(file.frames[0].end).toBe(end + 1);
  await page.reload();
  await expect(heads).toContainText('edited');

  await heads.getByRole('button', { name: 'Remove frame' }).click();
  await expect(heads).toHaveCount(0);
  await expect(page.locator('#template-text')).toContainText('# changed here');
  await page.keyboard.press('Control+z');
  await expect(heads).toHaveCount(1);
  await heads.getByRole('button', { name: '✕' }).click();
  await expect(heads).toHaveCount(0);
  file = await saved();
  expect(file.text.trimEnd()).toBe('# Ask in #platform first.\n# The end');
  noErrors();
});

/** A published template with a draft of its next version, made through the API. */
async function twoVersions(page: Page): Promise<{ v1: string; v2: string }> {
  const api = page.request;
  const { blocks } = await (await api.get('/api/v1/template-blocks')).json();
  const block = blocks.find((b: { slug: string; status: string }) => b.slug === 'k8s-service' && b.status === 'published').id;
  const data = {
    slug: `history-${Math.random().toString(36).slice(2, 8)}`,
    name: 'History test',
    description: 'First',
    parametersSchema: { properties: { app: { type: 'string' } }, required: ['app'] },
    composition: { files: [{ path: '{{% .app %}}.yaml', format: 'k8s-yaml', blocks: [{ block, bind: { name: '{{% .app %}}' } }] }] },
    exampleValues: { app: 'first-example' },
  };
  const v1 = (await (await api.post('/api/v1/templates', { data })).json()).id;
  for (const step of ['submit', 'publish']) expect((await api.post(`/api/v1/templates/${v1}/${step}`)).ok()).toBeTruthy();
  const v2 = (await (await api.post(`/api/v1/templates/${v1}/new-version`)).json()).id;
  const put = await api.put(`/api/v1/templates/${v2}`, { data: { ...data, description: 'Second', exampleValues: { app: 'second-example' } } });
  expect(put.ok(), await put.text()).toBeTruthy();
  return { v1, v2 };
}

test('history: compares versions, with unsaved changes, and opens one without leaving the page', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const { v1, v2 } = await twoVersions(page);
  await page.goto(`/templates/edit?id=${v2}#history`);
  await page.evaluate(() => ((window as unknown as { same: boolean }).same = true));
  await expect(page.locator('#history-tbody tr')).toHaveCount(2);
  // Against the published version at first, as a reviewer needs.
  await expect(page.locator('#diff-from option:checked')).toHaveText('v1 · published');
  const diff = page.locator('#diff-editor');
  await expect(diff).toContainText('description: First');
  await expect(diff).toContainText('description: Second');
  await page.selectOption('#diff-what', 'output');
  await expect(diff).toContainText('name: second-example');
  await expect(diff.locator('.line-delete').first()).toBeVisible(); // the changes are marked, not just listed
  await expect(diff.locator('.line-insert').first()).toBeVisible();
  await page.screenshot({ path: 'test-results/screens/composer-history.png', fullPage: true });

  // What's typed but not saved is part of the comparison.
  await page.getByRole('tab', { name: 'Template' }).click();
  await page.fill('#f-description', 'Third');
  await page.getByRole('tab', { name: 'History' }).click();
  await page.selectOption('#diff-what', 'definition');
  await expect(diff).toContainText('description: Third');

  // Opening another version asks first, then shows it read-only, in place.
  await page.locator(`[data-open-version="${v1}"]`).click();
  await page.click('#modal-cancel-btn');
  await expect(page).toHaveURL(new RegExp(`id=${v2}#history$`));
  await page.locator(`[data-open-version="${v1}"]`).click();
  await page.click('#modal-submit-btn');
  await expect(page).toHaveURL(new RegExp(`id=${v1}#history$`));
  await expect(page.locator('#tpl-title')).toHaveText('History test · v1');
  await expect(page.locator('#save-btn')).toBeHidden();
  await page.getByRole('tab', { name: 'Template' }).click();
  await expect(page.locator('#f-description')).toHaveValue('First');
  await expect(page.locator('#f-description')).toBeDisabled();
  expect(await page.evaluate(() => (window as unknown as { same?: boolean }).same), 'the page never reloaded').toBe(true);
  noErrors();
});

test('tabs work from the keyboard, and a reload keeps the tab', async ({ page }) => {
  await signIn(page);
  await page.goto('/templates/edit');
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
  await page.getByRole('tab', { name: 'Template' }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(page.locator('#panel-inputs')).toBeVisible();
  await expect(page.locator('#panel-template')).toBeHidden();
  await expect(page.getByRole('tab', { name: 'Inputs' })).toBeFocused();
  await page.reload();
  await expect(page.getByRole('tab', { name: 'Inputs' })).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('Tab');
  await page.getByRole('tab', { name: 'Inputs' }).focus();
  await page.keyboard.press('End');
  await expect(page.locator('#history-empty')).toContainText('once the template is saved');
});

test('the output sits beside the template on a wide screen, when turned on', async ({ page }) => {
  await signIn(page);
  await page.goto('/templates/edit');
  await expect(page.locator('#panel-output')).toBeHidden();
  await page.click('#dock-btn');
  await expect(page.locator('#panel-output')).toBeVisible();
  await page.reload();
  await expect(page.locator('#panel-output')).toBeVisible();
  await page.click('#dock-btn');
  await page.getByRole('tab', { name: 'Output' }).click();
  await expect(page.locator('#panel-output')).toBeVisible();
});

test('saving: Ctrl+S, what is typed meanwhile stays unsaved, and a refusal is brought into view', async ({ page }) => {
  await signIn(page);
  const { v2 } = await twoVersions(page);
  await page.setViewportSize({ width: 390, height: 600 });
  await page.goto(`/templates/edit?id=${v2}`);
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();

  // Hold the save until more has been typed.
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route(`**/api/v1/templates/${v2}`, async (route) => {
    if (route.request().method() === 'PUT') await held;
    await route.continue();
  });
  await page.fill('#f-description', 'Third');
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT');
  await page.keyboard.press('Control+s');
  await page.fill('#f-description', 'Fourth');
  release();
  expect((await saved).ok()).toBeTruthy();
  await expect(page.locator('#save-status')).toHaveText('Unsaved changes');
  await page.keyboard.press('Control+s');
  await expect(page.locator('#save-status')).toContainText('Saved');
  expect((await (await page.request.get(`/api/v1/templates/${v2}`)).json()).description).toBe('Fourth');

  // Scrolled to the end, a save that fails shows why.
  await page.fill('#f-name', '');
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await expect(page.locator('#editor-errors')).not.toBeInViewport();
  await page.click('#save-btn');
  await expect(page.locator('#editor-errors')).toBeInViewport();
  const [bar, error] = [await page.locator('.ws-bar').boundingBox(), await page.locator('#editor-errors').boundingBox()];
  expect(error!.y).toBeGreaterThanOrEqual(bar!.y + bar!.height - 1);
});

test('undo and redo: text, files and inputs, back to what was saved', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const { v2 } = await twoVersions(page);
  await page.goto(`/templates/edit?id=${v2}`);
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
  const undo = page.getByRole('button', { name: 'Undo' });
  const redo = page.getByRole('button', { name: 'Redo' });
  await expect(undo).toBeDisabled();
  await expect(redo).toBeDisabled();

  // A removed file comes back with its text and frames.
  await page.click('#remove-file-btn');
  await expect(page.locator('#no-files')).toBeVisible();
  await undo.click();
  await expect(page.locator('.frame-head')).toHaveCount(1);
  await expect(page.locator('#template-text')).toContainText('kind: Service');
  await expect(page.locator('#save-status')).toContainText('Last saved'); // nothing left to save

  // Typing is undone as a whole, and the cursor stays in the field.
  const path = page.locator('#f-path');
  await path.fill('');
  await path.pressSequentially('typed.yaml');
  await page.keyboard.press('Control+z');
  await expect(path).toHaveValue('{{% .app %}}.yaml');
  await expect(path).toBeFocused();
  await page.keyboard.press('Control+Shift+z');
  await expect(path).toHaveValue('typed.yaml');
  await page.keyboard.press('Control+z');
  await page.keyboard.press('Control+y');
  await expect(path).toHaveValue('typed.yaml');
  await expect(page.locator('#template-files [aria-pressed="true"]')).toHaveText('typed.yaml');

  // Undoing a change made on another tab shows it.
  await page.getByRole('tab', { name: 'Inputs' }).click();
  await page.getByTitle('Remove parameter').click();
  await expect(page.locator('#count-inputs')).toBeHidden();
  await page.getByRole('tab', { name: 'Template' }).click();
  await undo.click();
  await expect(page.locator('#panel-inputs')).toBeVisible();
  await expect(page.locator('#count-inputs')).toHaveText('1');
  await expect(page.locator('#param-app')).toHaveValue('second-example');

  // Saving keeps the steps: undoing past a save is a change again.
  await page.keyboard.press('Control+s');
  await expect(page.locator('#save-status')).toContainText('Saved');
  await undo.click();
  await expect(path).toHaveValue('{{% .app %}}.yaml');
  await expect(page.locator('#save-status')).toHaveText('Unsaved changes');
  await redo.click();
  await expect(page.locator('#save-status')).toContainText('Saved');

  // The text shares the same steps, and the cursor stays in it.
  await page.locator('.view-line', { hasText: 'kind: Service' }).click();
  await page.keyboard.press('End');
  await page.keyboard.type('X');
  await expect(page.locator('#template-text')).toContainText('kind: ServiceX');
  await page.keyboard.press('Control+z');
  await expect(page.locator('#template-text')).not.toContainText('kind: ServiceX');
  await page.keyboard.type('Y');
  await expect(page.locator('#template-text')).toContainText('kind: ServiceY');
  noErrors();
});
