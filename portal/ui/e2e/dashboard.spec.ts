import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

test('summary cards show real metrics and can be customized', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  // Start from the default layout (the database is shared between runs).
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });

  await page.goto('/');
  const cards = page.locator('#summary-cards .stat-tile');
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
  await expect(page.locator('#summary-cards .stat-tile')).toHaveCount(4);
  // The test machine is Linux, so storage and memory come back as percentages.
  await expect(page.locator('[data-card="host_storage"] .stat-value')).toHaveText(/^\d+%$/);
  await expect(page.locator('[data-card="host_memory"] .stat-value')).toHaveText(/^\d+%$/);
  await expect(page.locator('[data-card="host_load"] .stat-value')).toHaveText(/^\d+\.\d\d$/);
  await expect(page.locator('[data-card="container_cpu"] .stat-label')).toHaveText('Container CPU');
  await page.screenshot({ path: 'test-results/screens/dashboard-resources.png' });

  noErrors();
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
});

test('each user picks how the summary is drawn', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.request.put('/api/v1/me/dashboard', { data: { cards: ['host_memory', 'host_load', 'users'], view: 'quiet' } });
  const summary = page.locator('#summary-cards');

  await page.goto('/');
  await expect(summary.locator('.stat-tile')).toHaveCount(3);
  await expect(summary.locator('.stat-meter')).toHaveCount(0);

  const choose = async (view: string) => {
    await page.click('#customize-summary-btn');
    await page.locator(`input[name="dash-view"][value="${view}"]`).check();
    await page.click('#modal-submit-btn');
    await expect(summary).toHaveAttribute('data-view', view);
  };
  await choose('meters');
  await expect(summary.locator('[data-card="host_memory"] .stat-meter')).toHaveCount(1);
  await expect(summary.locator('[data-card="users"] .stat-meter')).toHaveCount(0);

  await choose('grouped');
  await expect(summary.locator('.stat-attention')).toContainText(/attention/);
  await expect(summary.locator('.stat-group h3')).toHaveText(['Containers and host', 'Portal']);

  // Saved to the account, and the cards are untouched.
  await page.reload();
  await expect(summary).toHaveAttribute('data-view', 'grouped');
  await expect(summary.locator('[data-card]')).toHaveCount(3);

  // Reset brings back both defaults.
  await page.click('#customize-summary-btn');
  await page.click('#dash-reset');
  await expect(page.locator('input[name="dash-view"][value="meters"]')).toBeChecked();
  await page.click('#modal-submit-btn');
  await expect(summary).toHaveAttribute('data-view', 'meters');
  await expect(summary.locator('.stat-tile')).toHaveCount(4);
  noErrors();
});

test('a card opens what is behind it, without leaving the page', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.request.put('/api/v1/me/dashboard', { data: { cards: ['audit_events', 'policy_violations', 'containers', 'container_memory', 'uptime'], view: 'meters' } });
  await page.goto('/');
  const modal = page.locator('#kintsugi-modal');
  const title = page.locator('#modal-title');

  // Signing in wrote an entry, so there's at least one. Keyboard works, and focus comes back.
  const events = page.locator('[data-card="audit_events"]');
  await events.focus();
  await page.keyboard.press('Enter');
  await expect(title).toHaveText('Audit events (24h)');
  await expect(modal.locator('.detail-list li').first()).toContainText('@');
  await page.keyboard.press('Escape');
  await expect(modal).toBeHidden();
  await expect(events).toBeFocused();

  await page.locator('[data-card="policy_violations"]').click();
  await expect(modal.locator('.detail-section h4')).toHaveText('Not passing');
  await expect(modal.locator('a[href="/audits"]')).toBeVisible();
  await page.click('#modal-cancel-x');

  // A card with nothing behind it still explains its figure.
  await page.locator('[data-card="uptime"]').click();
  await expect(page.locator('#modal-desc')).toContainText('last started');
  await expect(modal.locator('.card-figure')).toContainText('since');
  await page.click('#modal-cancel-x');

  // Grouped: the attention list opens the same details.
  await page.request.put('/api/v1/me/dashboard', { data: { view: 'grouped' } });
  await page.reload();
  await page.locator('.stat-row[data-card="uptime"]').click();
  await expect(title).toHaveText('Portal uptime');
  await page.click('#modal-cancel-x');
  await page.request.put('/api/v1/me/dashboard', { data: { view: 'meters' } });
  await page.reload();

  // Containers: the list, then one container's own details; a container card goes straight there.
  await page.locator('[data-card="containers"]').click();
  await expect(modal.locator('.detail-section h4')).toHaveText('Watched containers');
  const first = modal.locator('[data-open-container]').first();
  if ((await first.count()) > 0) {
    const name = (await first.textContent())!.trim();
    await first.click();
    await expect(title).toHaveText(name);
    await expect(modal.locator('.detail-section h4', { hasText: 'Resources' })).toBeVisible();
    await page.click('#modal-cancel-x');

    const chip = page.locator('[data-card="container_memory"] code');
    await expect(async () => {
      await page.reload();
      await expect(chip).toBeVisible({ timeout: 1000 }); // after the first sample
    }).toPass({ timeout: 20_000 });
    const largest = (await chip.textContent())!;
    await chip.click();
    await expect(title).toHaveText(largest);
    await expect(modal.locator('.detail-section h4', { hasText: 'Resources' })).toBeVisible();
    await page.click('#modal-cancel-x');
  }
  await expect(page).toHaveURL(/\/$/);
  noErrors();
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
});

test('HUD mode fills the screen and lists what changes', async ({ page }) => {
  await signIn(page);
  await page.request.put('/api/v1/me/dashboard', { data: { cards: ['containers', 'host_memory', 'users', 'uptime'], view: 'grouped' } });
  // Fixed numbers, changed by the test.
  let containers = { value: '7 / 7', detail: 'All running and healthy', tone: 'ok' };
  let down = false;
  await page.route('**/api/v1/dashboard', async (route) => {
    if (down) return route.fulfill({ status: 500, json: { error: 'internal error' } });
    const res = await route.fetch();
    const body = await res.json();
    body.cards = body.cards.map((c: { id: string }) => (c.id === 'containers' ? { ...c, ...containers } : c));
    await route.fulfill({ response: res, json: body });
  });
  await page.clock.install();
  await page.goto('/');
  const hud = page.locator('#hud');
  const alerts = page.locator('#hud-alerts');
  await expect(page.locator('.stat-row')).toHaveCount(4);

  await page.click('#hud-btn');
  await expect(hud.locator('.stat-tile')).toHaveCount(4); // tiles, whatever the style
  await expect(alerts).toContainText('No changes since');
  await expect(page.locator('#hud-updated')).toContainText('Updated');
  const box = (await hud.boundingBox())!;
  const view = await page.evaluate(() => [innerWidth, innerHeight]);
  expect([box.width, box.height]).toEqual(view);
  await expect(page.locator('#customize-summary-btn')).toBeHidden();

  containers = { value: '6 / 7', detail: '1 container stopped', tone: 'warn' };
  await page.clock.runFor(15_000);
  await expect(alerts.locator('li')).toContainText(/Containers running\s+7 \/ 7 → 6 \/ 7 · 1 container stopped/);
  await expect(page.locator('#card-containers')).toHaveClass(/changed/);
  await page.screenshot({ path: 'test-results/screens/hud.png' });

  // A change opens its card; closing that stays in the HUD.
  await alerts.locator('li button').click();
  await expect(page.locator('#modal-title')).toHaveText('Containers running');
  await page.click('#modal-cancel-x');
  await expect(hud).toHaveClass(/hud/);

  // The portal stops answering: the cards stay, and the header says so.
  down = true;
  await page.clock.runFor(15_000);
  await expect(page.locator('#hud-updated')).toContainText('Not updating since');
  await expect(hud.locator('.stat-tile')).toHaveCount(4);
  down = false;
  await page.clock.runFor(15_000);
  await expect(page.locator('#hud-updated')).toContainText(/^Updated/);

  await page.click('#hud-clear');
  await expect(alerts).toContainText('No changes since');

  // Back to the page as it was, and reachable again.
  await page.click('#hud-btn');
  await expect(hud).not.toHaveClass(/hud/);
  await expect(page.locator('.stat-row')).toHaveCount(4);
  await page.click('#customize-summary-btn');
  await expect(page.locator('#modal-title')).toHaveText('Customize summary');
  await page.click('#modal-cancel-x');
  await page.unroute('**/api/v1/dashboard');
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
});
