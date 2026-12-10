import { expect, test } from '@playwright/test';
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
  await page.click('#schema-editor button:has-text("Add parameter")');
  const row = page.locator('#schema-editor tbody tr').last();
  await row.locator('input').nth(0).fill('image');
  await row.locator('input[type=checkbox]').nth(1).check(); // required
  await page.fill('#examples-form #param-image', 'ghcr.io/acme/web:1.0.0');

  // Drag the Deployment block onto "new file".
  await page.locator('.palette-item', { hasText: 'Deployment (non-root)' }).dragTo(page.locator('#new-file-drop'));
  await expect(page.locator('.file-card')).toHaveCount(1);
  await expect(page.locator('[data-file-path="0"]')).toHaveValue('{{% .app %}}/k8s-deployment.yaml');
  await expect(page.locator('.instance.selected')).toContainText('Deployment (non-root)');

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
