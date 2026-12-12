import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

test('settings: tabs, /admin redirect, environments editor, costs, integrations', async ({ page }) => {
  // Removing an in-use environment answers 409 on purpose (the browser logs it too).
  const noErrors = watchForErrors(page, [/409/]);
  await signIn(page);

  await page.goto('/admin');
  await expect(page).toHaveURL(/\/settings#users$/);
  await expect(page.locator('.settings-tabs a:not([hidden])')).toHaveText(['Users & Access', 'Environments', 'Policies', 'Costs', 'GitHub', 'Branding', 'Access tokens', 'Integrations']);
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

  // Removing development is refused while a repository rule targets it, naming the rule.
  await page.click('#env-tbody [data-remove="0"]');
  await page.click('#env-save');
  await expect(page.locator('#env-problems')).toContainText('docker-watch-labels');
  await expect(page.locator('#env-problems')).toContainText('Policy Studio');
  await page.screenshot({ path: 'test-results/screens/settings-env-rule-conflict.png', fullPage: true });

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

test('branding: name in header, tab title and sign-in page; message on sign-in', async ({ page, browser }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const reset = () => page.request.put('/api/v1/settings/branding', { data: { name: 'Kintsugi', loginMessage: '' } });
  await reset();

  await page.goto('/settings#branding');
  await expect(page.locator('#brand-name')).toHaveValue('Kintsugi');
  await page.fill('#brand-name', 'Acme Platform Operations');
  await page.fill('#brand-message', 'Authorised staff only.\nLost your authenticator? Ask an admin.');
  await page.click('#brand-form button[type="submit"]');
  await expect(page.locator('#brand-status')).toHaveText('Saved.');
  // Applied without a reload, and on the next page load straight from the cache.
  await expect(page.locator('.topbar .brand-wordmark')).toHaveText('Acme Platform Operations');
  await expect(page).toHaveTitle('Settings — Acme Platform Operations');
  await page.goto('/');
  await expect(page.locator('.topbar .brand-wordmark')).toHaveText('Acme Platform Operations');
  await expect(page).toHaveTitle(/ — Acme Platform Operations$/);

  // Signed out: the sign-in page shows the name and the message.
  const anon = await browser.newPage();
  await anon.goto('/login');
  await expect(anon.locator('.brand-wordmark')).toHaveText('Acme Platform Operations');
  await expect(anon.locator('#login-message')).toHaveText('Authorised staff only.\nLost your authenticator? Ask an admin.');
  await anon.screenshot({ path: 'test-results/screens/login-branding.png' });
  await anon.setViewportSize({ width: 390, height: 844 });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await page.screenshot({ path: 'test-results/screens/branding-phone-header.png' });
  await anon.close();

  await reset();
  noErrors();
});

test('access tokens: create (shown once), use from a tool, revoke', async ({ page, playwright }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/settings#tokens');
  await page.fill('#token-name', 'e2e tool');
  await page.click('#token-form button[type="submit"]');
  const secretBox = page.locator('#modal-link');
  await expect(secretBox).toHaveValue(/^kpat_[0-9a-f]{48}$/);
  const secret = await secretBox.inputValue();
  await page.screenshot({ path: 'test-results/screens/settings-token-created.png' });
  await page.click('#modal-submit-btn');
  const row = page.locator('#token-tbody tr', { hasText: 'e2e tool' }).first();
  await expect(row).toContainText(secret.slice(0, 11));
  await expect(row).not.toContainText(secret);

  // A separate client with no cookies, like the VSCode extension.
  const tool = await playwright.request.newContext({ baseURL: new URL(page.url()).origin, extraHTTPHeaders: { Authorization: `Bearer ${secret}` } });
  expect((await tool.get('/api/v1/me')).status()).toBe(200);

  await row.locator('[data-revoke]').click();
  await page.click('#modal-submit-btn');
  await expect(row).toContainText('revoked');
  expect((await tool.get('/api/v1/me')).status()).toBe(401);
  await tool.dispose();
  noErrors();
});

test('users: an admin asked to sign in again sees why, next to the change', async ({ page }) => {
  // The server's answer when an SSO-only admin signed in more than 10 minutes ago
  // (stepup.go). Faked here: the e2e admin has an authenticator.
  const noErrors = watchForErrors(page, [/403/]);
  await signIn(page);
  await page.route('**/api/v1/admin/users', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.users.push({
      id: 'e2e-other', email: 'other@kintsugi.local', role: 'viewer', disabled: false, hasPassword: false,
      totpEnabled: false, providers: [], lastLoginAt: null, createdAt: new Date().toISOString(),
    });
    await route.fulfill({ response: res, json: body });
  });
  await page.route('**/api/v1/admin/users/e2e-other', (route) =>
    route.fulfill({ status: 403, json: { error: 'sign in again to confirm this action', code: 'reauth_required' } })
  );

  await page.goto('/settings#users');
  const role = page.locator('select[data-role-for="e2e-other"]');
  await role.selectOption('operator');
  await page.fill('#modal-confirm-code', '000000');
  await page.click('#modal-submit-btn');

  const dialog = page.locator('dialog[open]');
  await expect(dialog).toContainText('Sign in again to continue');
  await expect(dialog).toContainText('this change was not made');
  await page.screenshot({ path: 'test-results/screens/settings-users-sign-in-again.png', fullPage: true });
  await page.click('#modal-cancel-btn');
  await expect(role).toHaveValue('viewer');
  await expect(page.locator('#admin-error')).toBeHidden(); // not in the Invite a User card
  noErrors();
});
