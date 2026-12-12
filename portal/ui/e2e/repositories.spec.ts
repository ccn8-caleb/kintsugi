import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

// The browser tests' server has no GITHUB_SOURCES_FILE: the page says how to
// turn the sync on and offers no sync. The cards themselves are covered by
// the server tests against a fake GitHub.
test('with GitHub sync off, the Repositories page says how to turn it on', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/repositories');
  await expect(page.locator('#repo-off')).toBeVisible();
  await expect(page.locator('#repo-off')).toContainText('GITHUB_SOURCES_FILE');
  await expect(page.locator('#repo-sync')).toBeHidden();
  await expect(page.locator('.repo-card')).toHaveCount(0);
  await expect(page.locator('.nav-item.active')).toContainText('Repositories');
  noErrors();
});
