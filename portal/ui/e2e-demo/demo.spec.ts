import { expect, test, type Page } from '@playwright/test';

// The public demo, as a visitor sees it: every page in every role answers
// from the recordings with no miss, writes the demo keeps survive a reload,
// and the rest is refused or explained.

const ROLES = [
  { role: 'viewer', email: 'sam@example.net' },
  { role: 'operator', email: 'jordan@example.com' },
  { role: 'admin', email: 'avery@example.com' },
];

const PAGES = ['/', '/clusters', '/containers', '/audits', '/repositories', '/pipelines', '/secrets', '/templates', '/settings'];

/** Collects page errors and console errors; the demo logs each request it has no recording for as a warning. */
function watch(page: Page): { check: () => Promise<void> } {
  const errors: string[] = [];
  page.on('pageerror', (err) => errors.push(`page error: ${err.message}`));
  page.on('console', (msg) => {
    if (msg.type() === 'error' || msg.text().startsWith('Kintsugi demo:')) errors.push(`console: ${msg.text()}`);
  });
  page.on('response', (res) => {
    const url = new URL(res.url());
    if (res.status() >= 400 && !url.hostname.includes('fonts.g')) errors.push(`HTTP ${res.status()} ${url.pathname}`);
  });
  return {
    check: async () => {
      const misses = await page.evaluate(() => (window as unknown as { __kintsugiDemoMisses?: string[] }).__kintsugiDemoMisses ?? []);
      expect([...errors, ...misses.map((m) => `no recording: ${m}`)]).toEqual([]);
    },
  };
}

async function viewAs(page: Page, role: string): Promise<void> {
  // Only the first page: later the role switcher decides.
  await page.addInitScript((r) => {
    if (!sessionStorage.getItem('kintsugi_demo_role')) sessionStorage.setItem('kintsugi_demo_role', JSON.stringify(r));
  }, role);
}

for (const { role, email } of ROLES) {
  for (const path of PAGES) {
    test(`${path} as ${role} answers from the recordings`, async ({ page }) => {
      const w = watch(page);
      await viewAs(page, role);
      await page.goto(path);
      await expect(page.locator('.demo-banner')).toContainText('synthetic data and public scans of infra-nexus');
      await expect(page.locator('#operator-badge')).toContainText(email);
      await page.waitForLoadState('networkidle');
      await w.check();
    });
  }
}

test('template pages and the preview answer from the recordings', async ({ page }) => {
  const w = watch(page);
  await viewAs(page, 'admin');
  await page.goto('/templates');
  const list = await page.evaluate(() => fetch('/api/v1/templates').then((r) => r.json()));
  const published = (list.templates as { id: string; status: string }[]).find((t) => t.status === 'published');
  expect(published, 'the demo has a published template').toBeTruthy();
  await page.goto(`/templates/use?id=${published!.id}`);
  await expect(page.locator('#file-tabs button').first()).toBeVisible();
  await expect(page.locator('#use-error')).toBeHidden();
  await page.goto(`/templates/edit?id=${published!.id}`);
  await page.waitForLoadState('networkidle');
  const blocks = await page.evaluate(() => fetch('/api/v1/template-blocks').then((r) => r.json()));
  await page.goto(`/templates/blocks/edit?id=${blocks.blocks[0].id}`);
  await page.waitForLoadState('networkidle');
  await w.check();
});

test('the template builder: a version waiting for review shows what it changes', async ({ page }) => {
  const w = watch(page);
  await viewAs(page, 'admin');
  await page.goto('/templates');
  await page.locator('#review-tbody').getByRole('link', { name: 'Review' }).first().click();
  await expect(page.locator('#history-tbody tr')).toHaveCount(2);
  await expect(page.locator('#diff-editor')).toContainText('replicas:');
  await expect(page.locator('#diff-editor .line-insert').first()).toBeVisible();
  await page.selectOption('#diff-what', 'output');
  await expect(page.locator('#diff-editor')).toContainText('replicas: 3');
  await page.getByRole('tab', { name: 'Output' }).click();
  await expect(page.locator('#preview-editor')).toContainText('kind: Deployment');
  await w.check();
});

test('the template builder: the text with its frames, and adding blocks to a new template', async ({ page }) => {
  await viewAs(page, 'admin');
  const heads = page.locator('.frame-head');
  for (const name of ['Service (ClusterIP)', 'Deployment (non-root)']) {
    await page.goto('/templates/edit');
    await page.locator('.palette-item', { hasText: name }).locator('button[data-add-block]').click();
    if (name.startsWith('Deployment')) await page.locator('[data-set="image"]', { hasText: 'Ask for it' }).click();
    await page.click('#block-add-btn');
    await expect(heads).toHaveCount(1);
    await expect(page.locator('#template-text')).toContainText('metadata:');
  }
});

test('every summary card opens its details from the recordings', async ({ page }) => {
  const w = watch(page);
  await viewAs(page, 'admin');
  await page.goto('/');
  const catalog = await page.evaluate(() => fetch('/api/v1/dashboard').then((r) => r.json()).then((d) => d.catalog.map((c: { id: string }) => c.id)));
  for (let i = 0; i < catalog.length; i += 12) {
    const ids: string[] = catalog.slice(i, i + 12);
    await page.evaluate((cards) => fetch('/api/v1/me/dashboard', { method: 'PUT', body: JSON.stringify({ cards }) }), ids);
    await page.reload();
    for (const id of ids) {
      await page.locator(`[data-card="${id}"]`).click();
      await expect(page.locator('#kintsugi-modal'), id).toBeVisible();
      await page.waitForLoadState('networkidle');
      await expect(page.locator('#modal-fields'), id).not.toContainText(/Could not load|Loading/);
      await page.click('#modal-cancel-x');
      await expect(page.locator('#kintsugi-modal'), id).toBeHidden();
    }
  }
  await w.check();
});

test('repositories show pull requests, and CI runs that lead to their pipeline steps', async ({ page }) => {
  const w = watch(page);
  await viewAs(page, 'viewer');
  await page.goto('/repositories');
  await expect(page.locator('.repo-card')).toHaveCount(4);
  await expect(page.locator('#repo-off')).toBeHidden();
  // A failing check comes first.
  await expect(page.locator('.repo-card').first()).toContainText('failing');

  const api = page.locator('[data-repo="example-shop/api"]');
  await api.locator('a', { hasText: '#212' }).click();
  await expect(page.locator('#demo-note')).toContainText('GitHub');
  await expect(page).toHaveURL(/\/repositories$/);

  // Every CI pill and branch finds its runs.
  for (const button of await page.locator('#repo-cards button[data-runs]').all()) {
    await button.evaluate((b) => (b as HTMLElement).click());
    await expect(page.locator('#repo-runs-title')).toContainText((await button.getAttribute('data-label'))!);
    await expect(page.locator('#repo-runs-tbody .repo-jobs li').first()).toBeVisible();
  }
  await api.locator('tr', { hasText: '#212' }).locator('button').click();
  await page.locator('#repo-runs a', { hasText: 'bh steps' }).click();
  await expect(page).toHaveURL(/\/pipelines\?.*run=ci/);
  await expect(page.locator('body')).toContainText('go test');
  await w.check();
});

test('the sign-in page goes to the Overview', async ({ page }) => {
  await page.goto('/login');
  await expect(page).toHaveURL(/\/$/);
  await expect(page.locator('.demo-banner')).toBeVisible();
});

test('the role switcher changes who you are', async ({ page }) => {
  await page.goto('/');
  await expect(page.locator('#operator-badge')).toContainText('avery@example.com');
  await page.selectOption('#demo-role', 'viewer');
  await expect(page.locator('#operator-badge')).toContainText('sam@example.net');
});

test('a draft kept in the tab: created, submitted, published as admin, and in the audit log', async ({ page }) => {
  await viewAs(page, 'operator');
  await page.goto('/templates');
  const created = await page.evaluate(async () => {
    const res = await fetch('/api/v1/template-blocks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ slug: 'demo-visitor-block', name: 'Visitor block', description: '', category: 'config', format: 'yaml', body: 'a: 1\n', placement: { mode: 'file' }, requires: [], parametersSchema: {} }),
    });
    return { status: res.status, body: await res.json() };
  });
  expect(created.status).toBe(201);
  const submit = await page.evaluate((id) => fetch(`/api/v1/template-blocks/${id}/submit`, { method: 'POST' }).then((r) => r.status), created.body.id);
  expect(submit).toBe(200);
  // An operator can't publish.
  const refused = await page.evaluate((id) => fetch(`/api/v1/template-blocks/${id}/publish`, { method: 'POST' }).then((r) => r.status), created.body.id);
  expect(refused).toBe(403);

  await page.selectOption('#demo-role', 'admin');
  await expect(page.locator('#operator-badge')).toContainText('avery@example.com');
  const published = await page.evaluate((id) => fetch(`/api/v1/template-blocks/${id}/publish`, { method: 'POST' }).then((r) => r.json()), created.body.id);
  expect(published.status).toBe('published');
  const log = await page.evaluate(() => fetch('/api/v1/audit/log?limit=50').then((r) => r.json()));
  expect(log.entries.slice(0, 3).map((e: { action: string }) => e.action)).toEqual([
    'template.block.publish',
    'template.block.submit',
    'template.block.create',
  ]);

  // "Undo my changes" forgets it.
  await page.click('.demo-banner button');
  await expect(page.locator('#operator-badge')).toContainText('avery@example.com');
  const after = await page.evaluate(() => fetch('/api/v1/template-blocks').then((r) => r.json()));
  expect(after.blocks.some((b: { slug: string }) => b.slug === 'demo-visitor-block')).toBe(false);
});

test('refused writes and links out of the demo explain themselves', async ({ page }) => {
  await page.goto('/settings');
  const res = await page.evaluate(() =>
    fetch('/api/v1/admin/invites', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"email":"x@example.com"}' }).then(async (r) => ({ status: r.status, body: await r.json() })),
  );
  expect(res.status).toBe(403);
  expect(res.body.error).toContain('Not available in the demo');

  await page.goto('/containers');
  await page.waitForLoadState('networkidle');
  await page.evaluate(() => {
    const a = Object.assign(document.createElement('a'), { href: 'vscode://file/example', textContent: 'open' });
    a.id = 'demo-test-link';
    document.body.append(a);
  });
  await page.click('#demo-test-link');
  await expect(page.locator('#demo-note')).toContainText('VSCode');
});

test("a rule's dry-run as the editor opens it answers from the recordings; an edited one explains", async ({ page }) => {
  await page.goto('/settings#policies');
  // A rule with no change open, so its fields can be edited.
  await page.locator('#policy-tbody button.btn-ceramic[data-open]', { hasText: 'Edit' }).first().click();
  const editor = page.locator('#policy-editor-view');
  await editor.locator('[data-action="dry-run"]').click();
  await expect(page.locator('#policy-dry-run')).toContainText('Dry run');
  await expect(page.locator('#policy-editor-problems')).toBeHidden();

  await editor.locator('[name="description"]').fill('Changed in the demo');
  await editor.locator('[data-action="dry-run"]').click();
  await expect(page.locator('#policy-editor-problems')).toContainText('runs on the server in a full install');
});
