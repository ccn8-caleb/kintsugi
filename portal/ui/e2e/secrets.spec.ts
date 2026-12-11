import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

// The e2e server scans this repository (KINTSUGI_REPO_ROOT=..) with no store configured.
test('configs & secrets: repository and runtime inventory, no values', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/secrets');
  await expect(page.locator('#secrets-store')).toContainText('no store');

  // portal/docker-compose.yml takes the database password from the environment
  // (portal/.env): declared there, not hard-coded, and its value is never shown.
  const pg = page.locator('#secrets-tbody tr', { hasText: 'POSTGRES_PASSWORD' });
  await expect(pg).toContainText('portal/.env.example');
  await expect(pg).not.toContainText('Hard-coded');
  await expect(page.locator('body')).not.toContainText('localdevpassword');

  // A config shows its repository value.
  await expect(page.locator('[data-group="git"] tr', { hasText: 'POSTGRES_DB' })).toContainText('kintsugi_portal');
  // Configs are grouped by where they should live.
  await expect(page.locator('[data-group="environment"] tr', { hasText: 'PUBLIC_URL' })).toBeVisible();
  // The portal and the monitoring stack both declare GRAFANA_ROOT_URL.
  await expect(page.locator('[data-group="shared"] tr', { hasText: 'GRAFANA_ROOT_URL' })).toBeVisible();
  await expect(page.locator('#secrets-tbody tr', { hasText: 'POSTGRES_DB' })).toHaveCount(0);

  // Filters and search.
  await page.click('[data-filter="attention"]');
  await expect(page.locator('#configs-groups')).toContainText('Nothing matches');
  await page.click('[data-filter="all"]');
  await page.fill('#secrets-search', 'OIDC_MICROSOFT');
  await expect(page.locator('#secrets-tbody tr')).toHaveCount(1);
  await page.fill('#secrets-search', '');

  await pg.locator('[data-details]').first().click();
  await expect(page.locator('#modal-title')).toHaveText('POSTGRES_PASSWORD');
  await expect(page.locator('#kintsugi-modal')).toContainText('portal/docker-compose.yml');
  await expect(page.locator('#kintsugi-modal')).toContainText('portal/.env.example');
  await expect(page.locator('#kintsugi-modal')).not.toContainText('value written here');
  await expect(page.locator('#kintsugi-modal')).toContainText('Should live: in the secret store');
  await expect(page.locator('#modal-submit-btn')).toBeHidden(); // read-only: only the ✕ closes it
  await page.screenshot({ path: 'test-results/screens/secrets-details.png' });
  await page.keyboard.press('Escape');
  await page.screenshot({ path: 'test-results/screens/secrets.png', fullPage: true });

  const api = await (await page.request.get('/api/v1/secrets')).text();
  expect(api).not.toContain('localdevpassword');
  noErrors();
});
