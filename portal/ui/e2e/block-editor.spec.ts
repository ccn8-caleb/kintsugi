import { expect, test, type Page } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

/** Replaces the text of a Monaco editor (by its container ID) as a user would. */
async function setEditorText(page: Page, containerId: string, text: string): Promise<void> {
  await page.locator(`#${containerId} .view-lines`).click();
  await page.keyboard.press('ControlOrMeta+A');
  await page.keyboard.press('Delete');
  await page.keyboard.insertText(text);
}

test('create, preview, submit and publish a block', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const slug = `owner-label-${Math.random().toString(36).slice(2, 7)}`;

  await page.goto('/templates');
  await page.click('#new-block-btn');
  await expect(page).toHaveURL(/\/templates\/blocks\/edit$/);
  await expect(page.locator('#block-form[data-ready]')).toBeAttached();

  await page.fill('#f-name', 'Owner label');
  await page.fill('#f-slug', slug);
  await page.selectOption('#f-category', 'kubernetes');
  await page.selectOption('#f-format', 'k8s-yaml');
  await page.fill('#f-description', 'Adds an owner label to Deployments');
  await page.selectOption('#f-mode', 'merge');
  await page.fill('#f-select', 'kind=Deployment');
  await page.fill('#f-path', 'metadata.labels');
  await page.fill('#f-requires', 'k8s-deployment');

  // One parameter with a default.
  await page.click('#schema-editor button:has-text("Add parameter")');
  const row = page.locator('#schema-editor tbody tr').last();
  await row.locator('input').nth(0).fill('owner');
  await row.locator('input').nth(2).fill('platform');

  await setEditorText(page, 'body-editor', 'kintsugi.io/owner: {{% .owner %}}\n');

  // The preview runs inside the required Deployment block.
  await expect(page.locator('#preview-context')).toHaveValue(/.+/);
  await expect(page.locator('#preview-editor')).toContainText('kintsugi.io/owner: platform');
  await expect(page.locator('#preview-editor')).toContainText('kind: Deployment');

  // A syntax error shows up as a problem and a marker in the editor.
  await setEditorText(page, 'body-editor', 'kintsugi.io/owner: {{% .owner\n');
  await expect(page.locator('#preview-problems')).toContainText('line');
  await expect(page.locator('#body-editor .squiggly-error').first()).toBeVisible();
  await setEditorText(page, 'body-editor', 'kintsugi.io/owner: {{% .owner %}}\n');
  await expect(page.locator('#preview-problems')).toBeHidden();

  await page.click('#save-btn');
  await expect(page).toHaveURL(/\/templates\/blocks\/edit\?id=/);
  await expect(page.locator('#block-status')).toContainText('draft');
  await page.screenshot({ path: 'test-results/screens/block-editor.png', fullPage: true });

  await page.click('#submit-btn');
  await expect(page.locator('#block-status')).toContainText('in review');
  await expect(page.locator('#readonly-note')).toBeVisible();
  await page.click('#publish-btn');
  await expect(page.locator('#block-status')).toContainText('published');
  await expect(page.locator('#new-version-btn')).toBeVisible();

  await page.goto('/templates');
  await expect(page.locator('#blocks-tbody')).toContainText(slug);
  noErrors();
});

test('invalid blocks are rejected with reasons', async ({ page }) => {
  await signIn(page);
  await page.goto('/templates/blocks/edit');
  await expect(page.locator('#block-form[data-ready]')).toBeAttached();
  await page.fill('#f-name', 'Broken');
  await page.fill('#f-slug', 'Not A Slug');
  await page.click('#save-btn');
  await expect(page.locator('#editor-errors')).toContainText('slug must be');
  await expect(page).toHaveURL(/\/templates\/blocks\/edit$/);
});
