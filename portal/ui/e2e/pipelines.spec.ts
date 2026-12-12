import { readFileSync } from 'node:fs';
import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

// A real report written by bh v0.1.19 with GitHub Actions variables set:
// pipeline 42, six records, an --each run with a failing directory, and
// terraform test with its summary (internal/pipeline/testdata).
const report = readFileSync(new URL('../../internal/pipeline/testdata/bh-0.1.19-github.json', import.meta.url));
// The dev-mode CLI token (portal/internal/config).
const CLI_TOKEN = 'kintsugi-local-cli-token';

test('an uploaded bh report shows as a run with its steps', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  // A repository of its own, so runs left by earlier test runs don't get in the way.
  const repo = `e2e/pipelines-${Math.random().toString(36).slice(2, 8)}`;
  const upload = await page.request.post(`/api/v1/cli/pipeline-report?repository=${encodeURIComponent(repo)}`, {
    data: report,
    headers: {
      Authorization: `Bearer ${CLI_TOKEN}`,
      'Content-Type': 'application/json',
    },
  });
  expect(upload.ok(), await upload.text()).toBeTruthy();
  expect(await upload.json()).toMatchObject({
    records: 6,
    added: 6,
    skipped: 0,
  });

  await page.goto('/pipelines');
  await page.selectOption('#repo-filter', repo);
  const row = page.locator('#runs-tbody tr').first();
  await expect(row).toContainText(repo);
  await expect(row).toContainText('github #42');
  await expect(row).toContainText('failed');
  await expect(row.locator('a', { hasText: 'CI run' })).toHaveAttribute('href', 'https://github.com/example/infra/actions/runs/12345678');

  // Failed only still finds it; the steps of the run open below.
  await page.click('[data-outcome-filter="failed"]');
  await expect(page.locator('#runs-tbody tr').first()).toContainText(repo);
  await page.locator('#runs-tbody button[data-run="0"]').click();
  await expect(page.locator('#run-section')).toBeVisible();
  await expect(page.locator('#run-title')).toContainText(`${repo} · github #42`);
  const records = page.locator('#records-tbody');
  await expect(records).toContainText('terraform test · 2 directories');
  await expect(records).toContainText('3 passed, 0 failed, 1 skipped');
  await expect(records).toContainText('sh -c (+3 not recorded)');
  await page.screenshot({
    path: 'test-results/screens/pipelines-run.png',
    fullPage: true,
  });

  // Steps over time covers the chosen repository.
  await expect(page.locator('#steps-scope')).toContainText(repo);
  await expect(page.locator('#steps-tbody tr')).toHaveCount(4);

  // A link from the Repositories page opens the run directly.
  await page.goto(`/pipelines?${new URLSearchParams({ repository: repo, run: 'ci:github:42' })}`);
  await expect(page.locator('#run-section')).toBeVisible();
  await expect(page.locator('#run-title')).toContainText(`${repo} · github #42`);
  await expect(page.locator('#repo-filter')).toHaveValue(repo);
  noErrors();
});

test('the Pipelines card can go on the overview', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  const res = await page.request.put('/api/v1/me/dashboard', {
    data: { cards: ['pipelines'] },
  });
  expect(res.ok()).toBeTruthy();
  await page.goto('/');
  await expect(page.locator('#summary-cards')).toContainText('Pipeline runs (7d)');
  // Back to the default cards for the other tests.
  await page.request.put('/api/v1/me/dashboard', { data: { reset: true } });
  noErrors();
});
