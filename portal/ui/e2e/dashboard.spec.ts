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
  await expect(page.locator('#dash-count')).toHaveText('4 of 12 cards');
  await page.locator('[data-toggle-card="users"]').check();
  await page.locator('[data-toggle-card="uptime"]').check();
  await page.locator('[data-toggle-card="monthly_cost"]').uncheck();
  // Order is now containers, policy_violations, last_scan, users, uptime: three moves to the top.
  for (let i = 0; i < 3; i++) await page.locator('[data-move-card="users:-1"]').click();
  await expect(page.locator('[data-move-card="users:-1"]')).toBeDisabled();
  await expect(page.locator('#dash-count')).toHaveText('5 of 12 cards');
  await page.click('#modal-submit-btn');

  await expect(cards).toHaveCount(5);
  await expect(cards.first()).toHaveAttribute('data-card', 'users');
  await expect(page.locator('[data-card="monthly_cost"]')).toHaveCount(0);
  await page.reload();
  await expect(cards.first()).toHaveAttribute('data-card', 'users');

  // Hosting cost (admin) lives in Settings → Costs; the estimate updates live and the card shows it.
  await page.click('#customize-summary-btn');
  await page.locator('[data-toggle-card="monthly_cost"]').check();
  await expect(page.locator('#dash-cost-link a')).toHaveAttribute('href', '/settings#costs');
  await page.click('#modal-submit-btn');
  await expect(page.locator('[data-card="monthly_cost"]')).toBeVisible();

  await page.goto('/settings#costs');
  await page.fill('#cost-watts', '150');
  await page.fill('#cost-price', '0.30');
  await page.fill('#cost-currency', 'eur');
  await page.fill('#cost-fixed', '40');
  await page.fill('#cost-note', 'fibre + NAS financing');
  // 150 W × 730 h = 109.5 kWh × 0.30 = 32.85 + 40 = 72.85
  await expect(page.locator('#cost-estimate')).toContainText('72.85');
  await page.click('#cost-form button[type="submit"]');
  await expect(page.locator('#cost-status')).toHaveText('Saved.');

  await page.goto('/');
  await expect(page.locator('[data-card="monthly_cost"] .stat-value')).toHaveText('72.85 EUR');
  await page.screenshot({ path: 'test-results/screens/dashboard.png' });
  noErrors(); // the next step causes an intended 400

  // Invalid cost input is reported on the form.
  await page.goto('/settings#costs');
  await page.fill('#cost-currency', 'E1'); // the field caps length at 3; digits are still invalid
  await page.click('#cost-form button[type="submit"]');
  await expect(page.locator('#cost-problems')).toContainText('currency');
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
});

test('host resource cards report real usage', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.request.put('/api/v1/me/dashboard', {
    data: { cards: ['host_storage', 'host_memory', 'host_load', 'container_cpu'] },
  });

  await page.goto('/');
  await expect(page.locator('#summary-cards .ceramic-stat')).toHaveCount(4);
  // The test machine is Linux, so storage and memory come back as percentages.
  await expect(page.locator('[data-card="host_storage"] .stat-value')).toHaveText(/^\d+%$/);
  await expect(page.locator('[data-card="host_memory"] .stat-value')).toHaveText(/^\d+%$/);
  await expect(page.locator('[data-card="host_load"] .stat-value')).toHaveText(/^\d+\.\d\d$/);
  await expect(page.locator('[data-card="container_cpu"] .stat-label')).toHaveText('Container CPU');
  await page.screenshot({ path: 'test-results/screens/dashboard-resources.png' });

  noErrors();
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
});
