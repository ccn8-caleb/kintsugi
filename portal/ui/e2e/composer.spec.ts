import { expect, test, type Page } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

// Tall enough that palette and drop targets are on screen together: Playwright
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

  // Drag the Deployment block onto "new file".
  await page.locator('.palette-item', { hasText: 'Deployment (non-root)' }).dragTo(page.locator('#new-file-drop'));
  await expect(page.locator('.file-card')).toHaveCount(1);
  await expect(page.locator('[data-file-path="0"]')).toHaveValue('{{% .app %}}/k8s-deployment.yaml');
  await expect(page.locator('.instance.selected')).toContainText('Deployment (non-root)');

  await expect(page.locator('#count-output')).toHaveClass(/bad/); // and the Output tab counts it
  // The required "name" binding is missing until set: the block is marked.
  await expect(page.locator('.instance.has-problem')).toHaveCount(1);
  await page.locator('#inspector [data-bind="name"]').focus();
  await page.locator('#inspector [data-insert-param="app"]').click();
  await expect(page.locator('#inspector [data-bind="name"]')).toHaveValue('{{% .app %}}');
  await page.locator('#inspector [data-bind="image"]').focus();
  await page.locator('#inspector [data-insert-param="image"]').click();
  await expect(page.locator('.instance.has-problem'), await page.locator('#problems').innerText()).toHaveCount(0, { timeout: 8000 });

  // Drag the probes block into the existing file; add the Service with the "+" button.
  await page.locator('.palette-item', { hasText: 'liveness' }).dragTo(page.locator('.file-card').first());
  await page.locator('.palette-item', { hasText: 'Service (ClusterIP)' }).locator('button[data-add-block]').click();
  await expect(page.locator('.file-card .instance')).toHaveCount(3);
  await page.locator('#inspector [data-bind="name"]').fill('{{% .app %}}');

  // Typing in the path keeps focus while the preview refreshes.
  const pathInput = page.locator('[data-file-path="0"]');
  await pathInput.fill('');
  await pathInput.pressSequentially('gitops/apps/{{% .app %}}/app.yaml', { delay: 15 });
  await expect(pathInput).toBeFocused();
  await expect(pathInput).toHaveValue('gitops/apps/{{% .app %}}/app.yaml');

  // Live preview with the example values.
  await expect(page.locator('#file-path')).toHaveText('gitops/apps/demo/app.yaml');
  await expect(page.locator('#preview-editor')).toContainText('kind: Deployment');
  await expect.poll(() => previewed('gitops/apps/demo/app.yaml')).toContain('livenessProbe');
  expect(previewed('gitops/apps/demo/app.yaml')).toContain('kind: Service');
  await expect(page.locator('#problems')).toBeHidden();
  await page.screenshot({ path: 'test-results/screens/composer.png', fullPage: true });

  // Reordering: move the Service above the probes.
  await page.locator('.file-card .instance').nth(2).locator('button[aria-label="Move up"]').click();
  await expect(page.locator('.file-card .instance').nth(1)).toContainText('Service');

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

test('blocks of the wrong format are refused', async ({ page }) => {
  await signIn(page);
  await page.goto('/templates/edit');
  await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
  await page.locator('.palette-item', { hasText: 'Deployment (non-root)' }).dragTo(page.locator('#new-file-drop'));
  await page.locator('.palette-item', { hasText: 'S3 bucket' }).dragTo(page.locator('.file-card').first());
  await expect(page.locator('#editor-errors')).toContainText("can't go into a k8s-yaml file");
  await expect(page.locator('.file-card .instance')).toHaveCount(1);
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

test('the output sits beside the template on a wide screen, unless turned off', async ({ page }) => {
  await signIn(page);
  await page.goto('/templates/edit');
  await expect(page.locator('#panel-output')).toBeVisible();
  await page.click('#dock-btn');
  await expect(page.locator('#panel-output')).toBeHidden();
  await page.reload();
  await expect(page.locator('#panel-output')).toBeHidden();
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
