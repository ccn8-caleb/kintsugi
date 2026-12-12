import { expect, test } from '@playwright/test';
import { signIn, watchForErrors } from './helpers';

test('platform containers: compact table, details modal, Grafana links', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  // Start from the list view (the choice is per user and the database is shared between runs).
  await page.request.put('/api/v1/me/container-view', { data: { view: 'list' } });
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
  await expect(page.locator('#modal-cancel-x')).toBeVisible();
  await expect(page.locator('#modal-submit-btn')).toBeHidden(); // read-only: only the ✕ closes it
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
  await page.locator('#containers-detail-tbody tr', { hasText: name }).locator('button.btn-ceramic[data-details]').click();
  await expect(modal).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(modal).toBeHidden();

  noErrors();
});

test('overview: container icons open their details in place', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/');
  await expect(page.locator('#docker-daemon-status .pill')).toBeVisible();
  await expect(page.getByText('Logs CLI', { exact: true }).filter({ visible: true })).toHaveCount(0);

  const icons = page.locator('#watched-containers-grid a.container-icon');
  const summary = page.locator('#watched-containers-summary');
  test.skip((await icons.count()) === 0 && (await summary.isHidden()), 'needs a running Docker container labelled kintsugi.watch=true');

  test.skip((await icons.count()) === 0, 'every watched container is healthy and the panel is collapsed to a summary');
  const panel = page.locator('section.card', { has: page.locator('#watched-containers-grid') });
  await panel.screenshot({ path: 'test-results/screens/overview-container-icons.png' });
  await page.click('#theme-toggle');
  await panel.screenshot({ path: 'test-results/screens/overview-container-icons-toggled.png' });

  // Each icon is labelled "<name>: <state>" and links to its details.
  const icon = icons.first();
  const label = (await icon.getAttribute('aria-label'))!;
  const name = label.slice(0, label.indexOf(':'));
  await expect(icon).toHaveAttribute('href', `/containers?container=${encodeURIComponent(name)}`);

  await icon.click();
  await expect(page.locator('#modal-title')).toHaveText(name);
  await expect(page.locator('#kintsugi-modal .detail-section h4', { hasText: 'Resources' })).toBeVisible();
  await expect(page).toHaveURL(/\/$/);
  await page.keyboard.press('Escape');
  await expect(page.locator('#kintsugi-modal')).toBeHidden();

  // The link itself (a new tab, a bookmark) opens them on the Containers page.
  await page.goto((await icon.getAttribute('href'))!);
  await expect(page).toHaveURL(/\/containers$/); // the parameter is dropped once used
  await expect(page.locator('#kintsugi-modal')).toBeVisible();
  await expect(page.locator('#modal-title')).toHaveText(name);

  noErrors();
});

test('environment filter: options from settings, remembered, filters containers', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.goto('/containers');
  const filter = page.locator('#env-filter');
  await expect(filter.locator('option')).toHaveText(['All Envs', 'Development', 'Staging', 'Production']);

  const rows = page.locator('#containers-detail-tbody .link-button');
  await expect(page.locator('#docker-daemon-status .pill')).toBeVisible();
  test.skip((await rows.count()) === 0, 'needs a running Docker container labelled kintsugi.watch=true');

  // Unlabelled containers fall back to the host default, development.
  await expect(page.locator('#containers-detail-tbody .env-tag').first()).toHaveText('Development');
  await page.screenshot({ path: 'test-results/screens/containers-env.png' });

  await filter.selectOption('staging');
  await expect(rows).toHaveCount(0);
  await expect(page.locator('#workload-view .view-empty')).toContainText('No watched containers in Staging');

  await page.reload();
  await expect(filter).toHaveValue('staging');
  await filter.selectOption('all'); // leave the shared browser state clean
  await expect(rows.first()).toBeVisible();
  noErrors();
});

test('container views: tiles grouped with sparklines, remembered per user', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.request.put('/api/v1/me/container-view', { data: { view: 'list' } });
  await page.goto('/containers');
  await expect(page.locator('.view-switch [aria-checked="true"]')).toHaveText('☰ List');
  await expect(page.locator('#docker-daemon-status .pill')).toBeVisible();
  test.skip((await page.locator('#containers-detail-tbody .link-button').count()) === 0, 'needs a running Docker container labelled kintsugi.watch=true');

  await page.click('.view-switch [data-view="tile"]');
  await expect(page.locator('.workload-tile').first()).toBeVisible();
  await expect(page.locator('[data-for-view="tile"]')).toBeVisible();
  const groups = await page.locator('.tile-group-head').count();
  await page.selectOption('#tile-grouping', 'tier');
  await expect(page.locator('.tile-group').first()).toBeVisible();
  await page.screenshot({ path: 'test-results/screens/containers-tiles.png', fullPage: true });
  expect(groups).toBeGreaterThan(0);

  // Remembered after a reload; a tile opens the same Details modal.
  await page.reload();
  await expect(page.locator('.view-switch [aria-checked="true"]')).toHaveText('▦ Tiles');
  await expect(page.locator('#tile-grouping')).toHaveValue('tier');
  const first = page.locator('.workload-tile .link-button').first();
  const name = (await first.textContent())!.trim();
  await first.click();
  await expect(page.locator('#modal-title')).toHaveText(name);
  await expect(page.locator('#kintsugi-modal .detail-section h4', { hasText: 'Network & access' })).toBeVisible();
  await page.keyboard.press('Escape');

  await page.selectOption('#tile-grouping', 'group');
  await page.click('.view-switch [data-view="list"]');
  await expect(page.locator('table')).toBeVisible();
  noErrors();
});

test('network view: map, peers toggle, keyboard opens details', async ({ page }) => {
  const noErrors = watchForErrors(page);
  await signIn(page);
  await page.request.put('/api/v1/me/container-view', { data: { view: 'network' } });
  await page.goto('/containers');
  await expect(page.locator('.view-switch [aria-checked="true"]')).toHaveText('⛓ Network');
  await expect(page.locator('#docker-daemon-status .pill')).toBeVisible();
  const containers = page.locator('.net-map .net-container');
  test.skip((await page.locator('.net-map').count()) === 0, 'needs a running Docker container labelled kintsugi.watch=true');

  await expect(page.locator('.net-map .net-hub').first()).toBeVisible();
  const watched = await page.locator('.net-map .net-container:not(.is-peer)').count();
  expect(watched).toBeGreaterThan(0);

  // Peers: hiding them leaves only watched containers; the choice is remembered.
  const peers = await page.locator('.net-map .net-container.is-peer').count();
  await page.locator('#network-peers').setChecked(false);
  await expect(containers).toHaveCount(watched);
  await page.reload();
  await expect(page.locator('#network-peers')).not.toBeChecked();
  await expect(containers).toHaveCount(watched);
  await page.locator('#network-peers').setChecked(true);
  await expect(containers).toHaveCount(watched + peers);

  // Keyboard: focus a container node and press Enter.
  const node = page.locator('.net-map .net-container:not(.is-peer)').first();
  const name = (await node.getAttribute('aria-label'))!.split(':')[0];
  await node.focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#modal-title')).toHaveText(name);
  await page.keyboard.press('Escape');

  await page.request.put('/api/v1/me/container-view', { data: { view: 'list' } });
  noErrors();
});
