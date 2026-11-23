import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

test('summary cards show real metrics and can be customized', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  // Start from the default layout (the database is shared between runs).
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });

  await page.goto('/');
  const cards = page.locator('#summary-cards .ceramic-stat');
  await expect(cards).toHaveCount(4);
  await expect(page.locator('[data-card="containers"] .stat-label')).toHaveText('Containers running');
  await expect(page.locator('[data-card="last_scan"]')).toBeVisible();

  // Customize: add Users and Portal uptime, drop the cost card, move Users first.
  await page.click('#customize-summary-btn');
  await expect(page.locator('#dash-count')).toHaveText('4 of 8 cards');
  await page.locator('[data-toggle-card="users"]').check();
  await page.locator('[data-toggle-card="uptime"]').check();
  await page.locator('[data-toggle-card="monthly_cost"]').uncheck();
  // Order is now containers, policy_violations, last_scan, users, uptime: three moves to the top.
  for (let i = 0; i < 3; i++) await page.locator('[data-move-card="users:-1"]').click();
  await expect(page.locator('[data-move-card="users:-1"]')).toBeDisabled();
  await expect(page.locator('#dash-count')).toHaveText('5 of 8 cards');
  await page.click('#modal-submit-btn');

  await expect(cards).toHaveCount(5);
  await expect(cards.first()).toHaveAttribute('data-card', 'users');
  await expect(page.locator('[data-card="monthly_cost"]')).toHaveCount(0);
  await page.reload();
  await expect(cards.first()).toHaveAttribute('data-card', 'users');

  // Hosting cost (admin): the estimate updates live and the card shows it.
  await page.click('#customize-summary-btn');
  await page.locator('[data-toggle-card="monthly_cost"]').check();
  await page.fill('#cost-watts', '150');
  await page.fill('#cost-price', '0.30');
  await page.fill('#cost-currency', 'eur');
  await page.fill('#cost-fixed', '40');
  await page.fill('#cost-note', 'fibre + NAS financing');
  // 150 W × 730 h = 109.5 kWh × 0.30 = 32.85 + 40 = 72.85
  await expect(page.locator('#cost-estimate')).toContainText('72.85');
  await page.screenshot({ path: 'test-results/screens/dashboard-settings.png' });
  await page.click('#modal-submit-btn');
  await expect(page.locator('[data-card="monthly_cost"] .stat-value')).toHaveText('72.85 EUR');

  await page.screenshot({ path: 'test-results/screens/dashboard.png' });
  noErrors(); // the next step causes an intended 400

  // Invalid cost input is reported inside the modal, which stays open.
  await page.click('#customize-summary-btn');
  await page.fill('#cost-currency', 'E1'); // the field caps length at 3; digits are still invalid
  await page.click('#modal-submit-btn');
  await expect(page.locator('#dash-problems')).toContainText('currency');
  await page.click('#modal-cancel-btn');
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
});
