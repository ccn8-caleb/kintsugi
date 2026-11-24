import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

test('settings: tabs, /admin redirect, environments editor, costs, integrations', async ({ page }) => {
  // Removing an in-use environment answers 409 on purpose (the browser logs it too).
  const noErrors = watchForErrors(page, [/409/]);
  await signIn(page);

  await page.goto('/admin');
  await expect(page).toHaveURL(/\/settings#users$/);
  await expect(page.locator('.settings-tabs a:not([hidden])')).toHaveText(['Users & Access', 'Environments', 'Costs', 'Integrations']);
  await expect(page.locator('#users-tbody tr').first()).toBeVisible();
  await expect(page.locator('.nav-item.active')).toHaveText('⚙ Settings');

  // Environments: add one; its slug follows the name.
  await page.click('.settings-tabs a[data-tab="environments"]');
  await expect(page.locator('#env-tbody tr')).toHaveCount(3);
  await page.click('#env-add');
  await page.locator('#env-tbody tr:last-child [data-field="name"]').fill('QA Lab');
  await expect(page.locator('#env-tbody tr:last-child [data-field="slug"]')).toHaveValue('qa-lab');
  await page.click('#env-save');
  await expect(page.locator('#env-status')).toHaveText('Saved.');
  await expect(page.locator('#env-tbody tr:last-child code')).toHaveText('qa-lab'); // now permanent
  await expect(page.locator('#env-filter option')).toHaveText(['All Envs', 'Development', 'Staging', 'Production', 'QA Lab']);
  await page.screenshot({ path: 'test-results/screens/settings-environments.png', fullPage: true });

  // Removing development (a seeded policy rule targets it) asks where its data goes.
  await page.click('#env-tbody [data-remove="0"]');
  await page.click('#env-save');
  await expect(page.locator('#env-reassign')).toBeVisible();
  await expect(page.locator('#env-reassign')).toContainText('1 policy rule');
  await page.screenshot({ path: 'test-results/screens/settings-reassign.png', fullPage: true });
  await page.click('#env-reassign-cancel');

  // Put things back: reload (drops the unsaved removal), then remove QA Lab, which has no data.
  await page.reload();
  await expect(page.locator('#env-tbody tr')).toHaveCount(4);
  await page.click('#env-tbody [data-remove="3"]');
  await page.click('#env-save');
  await expect(page.locator('#env-status')).toHaveText('Saved.');
  await expect(page.locator('#env-filter option')).toHaveCount(4);

  await page.click('.settings-tabs a[data-tab="costs"]');
  await expect(page).toHaveURL(/#costs$/);
  await expect(page.locator('#cost-estimate')).toContainText('per month');
  await page.screenshot({ path: 'test-results/screens/settings-costs.png', fullPage: true });

  await page.click('.settings-tabs a[data-tab="integrations"]');
  await expect(page.locator('#integrations-list dt').first()).toHaveText('Docker');
  await expect(page.locator('#integrations-list')).toContainText('Grafana');
  await page.screenshot({ path: 'test-results/screens/settings-integrations.png', fullPage: true });

  noErrors();
});
