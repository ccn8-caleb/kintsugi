import { expect, test } from '@playwright/test';
import { ADMIN, signIn, watchForErrors } from './helpers';

test('sign in through the login form', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await page.goto('/');
  await expect(page).toHaveURL(/\/login$/);
  // Dev mode pre-fills the local admin; the code is the dev bypass.
  await expect(page.locator('#email')).toHaveValue(ADMIN.email);
  await page.fill('#totp', ADMIN.totp);
  await page.click('#login-form button[type=submit]');
  await expect(page).toHaveURL(/\/$/);
  await expect(page.locator('#operator-badge')).toContainText(ADMIN.email);
  noErrors();
});

test('wrong code shows an error', async ({ page }) => {
  await page.goto('/login');
  await page.fill('#totp', '123456');
  await page.click('#login-form button[type=submit]');
  await expect(page.locator('#login-error')).toBeVisible();
  await expect(page).toHaveURL(/\/login$/);
});

const pages = [
  { path: '/', ready: '#cluster-tbody tr' },
  { path: '/clusters', ready: '#cluster-tbody tr' },
  { path: '/containers', ready: '#docker-daemon-status .pill' },
  { path: '/audits', ready: '#runs-tbody tr' },
  { path: '/pipelines', ready: '#runs-tbody tr' },
  { path: '/secrets', ready: '#secrets-tbody tr' },
  { path: '/templates', ready: '#blocks-tbody tr' },
  { path: '/settings', ready: '#users-tbody tr' },
];

for (const { path, ready } of pages) {
  test(`page ${path} renders without errors`, async ({ page }) => {
    const noErrors = watchForErrors(page);
    await signIn(page);
    await page.goto(path);
    await expect(page.locator(ready).first()).toBeVisible();
    await expect(page.locator('#operator-badge')).toContainText(ADMIN.email);
    await page.screenshot({ path: `test-results/screens${path === '/' ? '/overview' : path}.png`, fullPage: true });
    noErrors();
  });
}

test('sample data badges and the command drawer', async ({ page }) => {
  await signIn(page);
  await page.goto('/');
  await expect(page.locator('[data-sample="clusters"]')).toBeVisible();
  await page.locator('#cluster-tbody button[data-connect]').first().click();
  await expect(page.locator('#connect-panel')).toBeVisible();
  await expect(page.locator('#connect-snippet')).toContainText('aws eks update-kubeconfig');
  await page.click('#close-connect');
  await expect(page.locator('#connect-panel')).toBeHidden();
});

test('theme toggle persists', async ({ page }) => {
  await signIn(page);
  await page.goto('/');
  const before = await page.evaluate(() => document.documentElement.dataset.theme);
  await page.click('#theme-toggle');
  const after = await page.evaluate(() => document.documentElement.dataset.theme);
  expect(after).not.toBe(before);
  await page.reload();
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe(after);
});

test('footer: copyright range and licence on signed-in and sign-in pages', async ({ page, browser }) => {
  await signIn(page);
  await page.goto('/settings#branding'); // a short page: the footer still sits at the bottom of the window
  const footer = page.locator('.site-footer');
  await expect(footer).toContainText(`© ${new Date().getFullYear() > 2026 ? `2026–${new Date().getFullYear()}` : '2026'} Concatn8`);
  await expect(footer.getByRole('link', { name: 'MIT License' })).toHaveAttribute('href', 'https://opensource.org/license/mit');
  const { bottom, viewport } = await footer.evaluate((el) => ({ bottom: el.getBoundingClientRect().bottom, viewport: window.innerHeight }));
  expect(viewport - bottom).toBeLessThan(80);
  await page.screenshot({ path: 'test-results/screens/footer.png' });

  // Later years show a range.
  const anon = await browser.newPage();
  await anon.clock.setFixedTime(new Date('2028-03-01T12:00:00Z'));
  await anon.goto('/login');
  await expect(anon.locator('.site-footer')).toContainText('© 2026–2028 Concatn8');
  await expect(anon.locator('.site-footer')).toContainText('available under the MIT License.');
  await anon.screenshot({ path: 'test-results/screens/login-footer.png' });
  await anon.close();
});
