import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

const block = (slug: string) => ({
  slug,
  name: `E2E label ${slug.slice(-6)}`,
  category: 'kubernetes',
  format: 'k8s-yaml',
  description: 'e2e: delete and hide',
  placement: { mode: 'merge', path: 'metadata.labels' },
  parametersSchema: { properties: { owner: { type: 'string', default: 'platform' } } },
  body: 'kintsugi.io/owner: {{% .owner %}}\n',
});

test('catalog: delete a draft, hide and unhide a published block', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const slug = () => `e2e-label-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

  // Delete a draft from its editor.
  const draft = await (await page.request.post('/api/v1/template-blocks', { data: block(slug()) })).json();
  await page.goto(`/templates/blocks/edit?id=${draft.id}`);
  await expect(page.locator('#hide-version-btn')).toBeHidden();
  await page.click('#delete-version-btn');
  await expect(page.locator('#modal-submit-btn')).toHaveClass(/btn-danger/);
  await page.click('#modal-submit-btn');
  await expect(page).toHaveURL(/\/templates$/);
  expect((await page.request.get(`/api/v1/template-blocks/${draft.id}`)).status()).toBe(404);

  // Publish another, then hide it: it leaves the library, the toggle brings it back.
  const pub = await (await page.request.post('/api/v1/template-blocks', { data: block(slug()) })).json();
  await page.request.post(`/api/v1/template-blocks/${pub.id}/submit`);
  await page.request.post(`/api/v1/template-blocks/${pub.id}/publish`);
  await page.goto(`/templates/blocks/edit?id=${pub.id}`);
  await page.click('#hide-version-btn');
  await expect(page.locator('#block-status')).toContainText('hidden');
  await expect(page.locator('#unhide-version-btn')).toBeVisible();

  await page.goto('/templates');
  const row = page.locator('tr', { hasText: pub.slug });
  await expect(page.locator('#block-search')).toBeVisible();
  await expect(row).toHaveCount(0);
  await page.locator('#show-hidden').check();
  await expect(row).toContainText('hidden');
  await page.screenshot({ path: 'test-results/screens/library-hidden.png', fullPage: true });

  await page.goto(`/templates/blocks/edit?id=${pub.id}`);
  await page.click('#unhide-version-btn');
  await expect(page.locator('#hide-version-btn')).toBeVisible();
  // Published and unused: admins may delete it outright.
  await page.click('#delete-version-btn');
  await page.click('#modal-submit-btn');
  await expect(page).toHaveURL(/\/templates$/);
  noErrors();
});
