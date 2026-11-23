import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

test('platform containers: compact table, details modal, Grafana links', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/containers');
  await expect(page.locator('#docker-daemon-status .pill')).toBeVisible();
  await expect(page.locator('table th')).toHaveText(['Container', 'Image', 'State', 'CPU', 'Memory', 'Actions']);

  const names = page.locator('#containers-detail-tbody .link-button');
  const rows = await names.count();
  // CI starts one (see .github/workflows/ci.yml); locally, any watched container will do.
  test.skip(rows === 0, 'needs a running Docker container labelled kintsugi.watch=true');

  // State pills never wrap (a wrapped pill renders as a blob).
  const pillHeight = await page.locator('#containers-detail-tbody .pill').first().evaluate((el) => el.getBoundingClientRect().height);
  expect(pillHeight).toBeLessThan(30);

  // Every row links to its Grafana dashboard.
  await expect(page.locator('#containers-detail-tbody a[data-grafana-container]')).toHaveCount(rows);
  const name = (await names.first().textContent())!.trim();
  const grafana = page.locator(`#containers-detail-tbody a[data-grafana-container="${name}"]`);
  await expect(grafana).toHaveAttribute('href', new RegExp(`/d/kintsugi-containers\\?var-container=${name}$`));
  await expect(grafana).toHaveAttribute('target', '_blank');
  await page.screenshot({ path: 'test-results/screens/containers.png' });

  // Clicking the name opens the details modal.
  await names.first().click();
  const modal = page.locator('#kintsugi-modal');
  await expect(modal).toBeVisible();
  await expect(page.locator('#modal-title')).toHaveText(name);
  for (const heading of ['Resources', 'Container']) {
    await expect(modal.locator('.detail-section h4', { hasText: heading })).toBeVisible();
  }
  await expect(modal.locator('.detail-section h4', { hasText: /^Labels \(\d+\)$/ })).toBeVisible();
  await expect(modal.locator('.label-table')).toContainText('kintsugi.watch');
  await expect(modal.locator('a[data-grafana-container]')).toHaveAttribute('href', /var-container=/);
  await page.screenshot({ path: 'test-results/screens/container-details.png' });

  // CLI & Inspect closes the modal and opens the command drawer.
  await modal.locator('[data-modal-commands]').click();
  await expect(modal).toBeHidden();
  await expect(page.locator('#connect-panel')).toBeVisible();
  await expect(page.locator('#connect-panel')).toContainText(name);

  await page.click('#close-connect');
  await expect(page.locator('#connect-panel')).toBeHidden();

  // The Details button opens it again; Escape closes it.
  await page.locator(`#containers-detail-tbody button.btn-ceramic[data-details="${name}"]`).click();
  await expect(modal).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(modal).toBeHidden();

  noErrors();
});
