import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

// The e2e server scans this repository (KINTSUGI_REPO_ROOT=..) with no store configured.
test('configs & secrets: repository and runtime inventory, no values', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/secrets');
  await expect(page.locator('#secrets-store')).toContainText('no store');

  // portal/docker-compose.yml writes the dev database password in: flagged, value never shown.
  const pg = page.locator('#secrets-tbody tr', { hasText: 'POSTGRES_PASSWORD' });
  await expect(pg).toContainText('Hard-coded');
  await expect(pg).toContainText('portal/docker-compose.yml');
  await expect(page.locator('body')).not.toContainText('localdevpassword');

  // A config shows its repository value.
  await expect(page.locator('#configs-tbody tr', { hasText: 'POSTGRES_DB' })).toContainText('kintsugi_portal');

  // Filters and search.
  await page.click('[data-filter="hardcoded"]');
  await expect(page.locator('#configs-tbody')).toContainText('Nothing matches');
  await page.click('[data-filter="all"]');
  await page.fill('#secrets-search', 'OIDC_MICROSOFT');
  await expect(page.locator('#secrets-tbody tr')).toHaveCount(1);
  await page.fill('#secrets-search', '');

  await pg.locator('[data-details]').first().click();
  await expect(page.locator('#modal-title')).toHaveText('POSTGRES_PASSWORD');
  await expect(page.locator('#kintsugi-modal')).toContainText('value written here');
  await page.screenshot({ path: 'test-results/screens/secrets-details.png' });
  await page.keyboard.press('Escape');
  await page.screenshot({ path: 'test-results/screens/secrets.png', fullPage: true });

  const api = await (await page.request.get('/api/v1/secrets')).text();
  expect(api).not.toContain('localdevpassword');
  noErrors();
});
