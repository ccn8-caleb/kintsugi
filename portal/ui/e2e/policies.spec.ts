import { expect, test, type Page } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

/** The e2e database persists between runs: withdraw any change left open. */
async function withdrawOpenChanges(page: Page): Promise<void> {
  const list = await (await page.request.get('/api/v1/policies')).json();
  for (const e of list.rules) {
    if (e.change) await page.request.post(`/api/v1/policy-changes/${e.change.id}/withdraw`);
  }
}

test('policy studio: edit a rule, dry run, draft, review, withdraw', async ({ page }) => {
  // The invalid-id step at the end answers 400 on purpose (the browser logs it too).
  const noErrors = watchForErrors(page, [/400/]);
  await signIn(page);
  await withdrawOpenChanges(page);

  await page.goto('/settings#policies');
  const row = page.locator('#policy-tbody tr', { hasText: 'k8s-workload-labels' });
  await expect(row).toContainText('Active');
  await expect(page.locator('#policy-tbody tr')).toHaveCount(4);
  await page.screenshot({ path: 'test-results/screens/policies-list.png', fullPage: true });

  // Edit: block severity, and kintsugi.tier must be one of a list.
  await row.locator('button.btn-ceramic[data-open]').click();
  const editor = page.locator('#policy-editor-view');
  await expect(editor).toBeVisible();
  await editor.locator('[name="severity"]').selectOption('block');
  // The repository rule requires app.kubernetes.io/part-of, then kintsugi.tier.
  const tier = editor.locator('tr[data-req]').nth(1);
  await expect(tier.locator('[data-req-field="key"]')).toHaveValue('kintsugi.tier');
  await tier.locator('[data-req-field="kind"]').selectOption('oneOf');
  await tier.locator('[data-req-field="value"]').fill('app, data, edge, observability');

  await editor.locator('[data-action="dry-run"]').click();
  await expect(page.locator('#policy-dry-run')).toContainText('Repository version');
  await expect(page.locator('#policy-dry-run pre')).toContainText('severity: block');
  await expect(page.locator('#policy-dry-run pre')).toContainText('oneOf:');
  await page.screenshot({ path: 'test-results/screens/policies-editor.png', fullPage: true });

  await editor.locator('[data-action="save"]').click();
  await expect(editor.locator('.policy-banner')).toContainText('Draft');
  await editor.locator('[data-action="submit"]').click();
  await expect(editor.locator('.policy-banner')).toContainText('In review');
  await editor.locator('[data-action="approve"]').click();
  await expect(editor.locator('.policy-banner')).toContainText('Approved');
  await expect(editor.locator('[data-action="land"]')).toBeVisible();
  await page.screenshot({ path: 'test-results/screens/policies-approved.png', fullPage: true });

  // Back in the list the rule shows the pending change; withdraw it (landing needs VSCode).
  await editor.locator('[data-action="back"]').click();
  await expect(row).toContainText('Approved · not in repo yet');
  await row.locator('button.btn-ceramic[data-open]').click();
  await editor.locator('[data-action="withdraw"]').click();
  await expect(row).toContainText('Active');

  // A new rule with an invalid id is rejected with the server's reasons.
  await page.click('#policy-new');
  await editor.locator('[name="id"]').fill('Bad Id');
  await editor.locator('[name="description"]').fill('x');
  await editor.locator('[data-req-field="key"]').first().fill('team');
  await editor.locator('[data-action="save"]').click();
  await expect(page.locator('#policy-editor-problems')).toContainText('lowercase');

  await withdrawOpenChanges(page);
  noErrors();
});
