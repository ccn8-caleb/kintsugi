import { expect, test, type Page } from '@playwright/test';
import { signIn } from './helpers';

const PAGES = ['/', '/clusters', '/containers', '/audits', '/repositories', '/pipelines', '/secrets', '/templates', '/templates/use', '/templates/edit', '/templates/blocks/edit',
  '/settings#users', '/settings#environments', '/settings#policies', '/settings#costs', '/settings#branding', '/settings#tokens', '/settings#integrations', '/settings#github'];
// Phone widths (§5.4 applies at ≤640px). Tablets may scroll wide tables inside their frame.
const WIDTHS = [360, 390];

async function measure(page: Page) {
  return page.evaluate(() => {
    const vw = document.documentElement.clientWidth;
    const issues: string[] = [];
    if (document.documentElement.scrollWidth > vw + 1) issues.push(`page scrolls sideways (${document.documentElement.scrollWidth} > ${vw})`);
    const label = (el: Element) => (el.id ? `#${el.id}` : '') + (el.className && typeof el.className === 'string' ? '.' + el.className.split(' ').slice(0, 2).join('.') : '') + ` "${(el.textContent ?? '').trim().slice(0, 30)}"`;
    const visible = (el: Element) => { const r = el.getBoundingClientRect(); const s = getComputedStyle(el); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none'; };
    const inScroller = (el: Element) => Boolean(el.closest('.net-scroll, pre, .policy-yaml, .label-table, .monaco-editor, .seg')) || el.matches('.frame-fields-inner, .frame-box');
    // Touch targets on phones
    if (vw <= 640) {
      for (const el of document.querySelectorAll('button, .btn-ceramic, select, input:not([type=checkbox]):not([type=radio]):not([type=color]), .nav-item, a.link-button, .view-switch button, .settings-tabs a')) {
        if (!visible(el) || el.closest('#app-sidebar:not(.open)')) continue;
        const r = el.getBoundingClientRect();
        if (r.height < 43.5) issues.push(`small target ${Math.round(r.height)}px: ${el.tagName.toLowerCase()}${label(el)}`);
      }
    }
    // Things spilling past the viewport (outside intended scrollers)
    for (const el of document.querySelectorAll('main *')) {
      if (!visible(el) || inScroller(el)) continue;
      const r = el.getBoundingClientRect();
      if (r.right > vw + 1 && r.left < vw) issues.push(`overflows right by ${Math.round(r.right - vw)}px: ${el.tagName.toLowerCase()}${label(el)}`);
    }
    // A label that wraps must not run into the next line of its card
    for (const td of document.querySelectorAll('.table-wrap td[data-label]')) {
      if (vw > 640 || !visible(td) || getComputedStyle(td, '::before').content === 'none') continue;
      const before = getComputedStyle(td, '::before');
      if (parseFloat(before.height) > td.getBoundingClientRect().height + 1) issues.push(`label taller than its cell: ${(td as HTMLElement).dataset.label}`);
    }
    // Buttons that touch
    for (const row of document.querySelectorAll('.btn-row')) {
      const boxes = [...row.children].filter(visible).map((el) => el.getBoundingClientRect());
      if (boxes.some((a, i) => boxes.slice(i + 1).some((b) => a.left < b.right + 2 && b.left < a.right + 2 && a.top < b.bottom + 2 && b.top < a.bottom + 2))) issues.push(`buttons touch: ${label(row)}`);
    }
    // Tables that need sideways scrolling
    for (const w of document.querySelectorAll('.table-wrap')) {
      if (visible(w) && w.scrollWidth > w.clientWidth + 1) issues.push(`table scrolls sideways (${w.scrollWidth}/${w.clientWidth}): ${label(w.querySelector('th') ?? w)}`);
    }
    return [...new Set(issues)].slice(0, 25);
  });
}

// docs/visual-expectations.md §5.4: on phones no page scrolls sideways, nothing
// spills past the screen, tables are stacked cards, and controls are ≥ 44px.
test('phones: every page fits, in both themes', async ({ page }) => {
  test.setTimeout(180_000);
  await signIn(page);
  const blocks = await (await page.request.get('/api/v1/template-blocks')).json();
  const templates = await (await page.request.get('/api/v1/templates')).json();
  const ids: Record<string, string> = {
    '/templates/use': templates.templates.find((t: { status: string }) => t.status === 'published')?.id ?? '',
    '/templates/edit': templates.templates[0]?.id ?? '',
    '/templates/blocks/edit': blocks.blocks[0]?.id ?? '',
  };
  const problems: string[] = [];
  for (const theme of ['dark', 'light']) {
    await page.addInitScript((t) => localStorage.setItem('kintsugi_theme', t), theme);
    for (const w of WIDTHS) {
      await page.setViewportSize({ width: w, height: 800 });
      for (const p of PAGES) {
        await page.goto(ids[p] ? `${p}?id=${ids[p]}` : p);
        await page.waitForLoadState('networkidle');
        for (const issue of await measure(page)) problems.push(`${theme} ${w}px ${p}: ${issue}`);
      }
    }
  }
  expect(problems, problems.join('\n')).toEqual([]);
});

test('phones: long tables open a few rows at a time; wider screens show them all', async ({ page }) => {
  await signIn(page);
  const entry = (i: number) => ({ id: String(i), actorEmail: 'a@example.com', action: 'auth.login', target: `t${i}`, environment: 'all', createdAt: '2026-12-01T10:00:00Z' });
  await page.route('**/api/v1/audit/log?*', (route) => {
    const older = new URL(route.request().url()).searchParams.has('before');
    return route.fulfill({ json: older ? { entries: [entry(20), entry(21)], next: null } : { entries: Array.from({ length: 20 }, (_, i) => entry(i)), next: 'x' } });
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/audits');
  const card = page.locator('section.card', { has: page.locator('#audit-tbody') });
  const rows = card.locator('#audit-tbody tr').filter({ visible: true });
  const more = card.locator('.phone-more button');
  const older = page.locator('#audit-load-more');
  await expect(rows).toHaveCount(5);
  await expect(older).toBeHidden();
  await expect(more).toHaveText('Show 10 more (5 of 20 shown)');
  await more.click();
  await expect(rows).toHaveCount(15);
  await more.click();
  await expect(rows).toHaveCount(20);
  await expect(more).toBeHidden();
  // Then the next page, which opens in full.
  await older.click();
  await expect(rows).toHaveCount(22);

  await page.reload();
  await expect(rows).toHaveCount(5);
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(rows).toHaveCount(20);
  await expect(more).toBeHidden();
  await expect(older).toBeVisible();
});

test('phones: the closed menu is out of reach, the open one works', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  const menu = page.locator('#app-sidebar');
  await expect(menu).toBeHidden();
  await page.click('#mobile-menu-btn');
  await expect(menu).toBeVisible();
  await menu.getByRole('link', { name: 'Pipelines' }).click();
  await expect(page).toHaveURL(/\/pipelines$/);
  await expect(menu).toBeHidden();
});

test('phones: the block editor is view-only', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 390, height: 844 });
  const blocks = await (await page.request.get('/api/v1/template-blocks')).json();
  await page.goto(`/templates/blocks/edit?id=${blocks.blocks[0].id}`);
  await expect(page.locator('#readonly-note')).toContainText('needs a wider screen');
  await expect(page.locator('#save-btn')).toBeHidden();
});

for (const [name, viewport] of Object.entries({ phone: { width: 390, height: 844 }, tablet: { width: 820, height: 1180 } })) {
  test(`${name}: build a template by touch`, async ({ browser }) => {
    const context = await browser.newContext({ viewport, hasTouch: true, isMobile: true });
    const page = await context.newPage();
    await signIn(page);
    await page.goto('/templates/edit');
    await expect(page.locator('#tpl-fields[data-ready]')).toBeAttached();
    const sound = async (where: string) => {
      const issues = await measure(page);
      expect(issues, `${where}: ${issues.join('\n')}`).toEqual([]);
    };
    await page.fill('#f-name', `Made on a ${name}`);
    await page.fill('#f-slug', `touch-${Math.random().toString(36).slice(2, 8)}`);

    // Blocks are picked from a sheet, not dragged.
    await expect(page.locator('#palette')).toBeHidden();
    await page.tap('#add-block-btn');
    await sound('block sheet');
    await page.screenshot({ path: `test-results/screens/builder-${name}-blocks.png` });
    await page.locator('.palette-item', { hasText: 'Service (ClusterIP)' }).locator('button').tap();
    await expect(page.locator('#palette')).toBeHidden();

    // It asks for its settings, then its text is there, in fields: Monaco can't take a touch keyboard.
    await expect(page.locator('#setting-name')).toHaveValue('{{% .app %}}');
    await sound('block settings');
    await page.screenshot({ path: `test-results/screens/builder-${name}-settings.png` });
    await page.tap('#block-add-btn');
    const service = page.getByLabel('Text of Service (ClusterIP)');
    await expect(service).toHaveValue(/kind: Service/);
    await page.tap('#add-block-btn');
    await page.locator('.palette-item', { hasText: 'Deployment (non-root)' }).locator('button').tap();
    await page.locator('[data-set="image"]', { hasText: 'Ask for it' }).tap();
    await page.tap('#block-add-btn');
    const heads = page.locator('.frame-head');
    await expect(heads).toHaveCount(2);
    await page.tap('#undo-btn');
    await expect(heads).toHaveCount(1);
    await page.tap('#redo-btn');
    await expect(heads).toHaveCount(2);

    // Editing marks the block; its actions are in a menu.
    await service.fill(`${await service.inputValue()}\n# ours`);
    await expect(heads.first()).toContainText('edited');
    await heads.first().locator('.frame-more').tap();
    await sound('block menu');
    await page.screenshot({ path: `test-results/screens/builder-${name}-menu.png` });
    await heads.first().locator('.frame-more').tap();
    await heads.nth(1).locator('.frame-more').tap();
    await heads.nth(1).getByRole('button', { name: 'Delete block' }).tap();
    await expect(heads).toHaveCount(1);
    await sound('template');
    await page.screenshot({ path: `test-results/screens/builder-${name}-template.png`, fullPage: true });

    for (const tab of ['Inputs', 'Output', 'History']) {
      await page.getByRole('tab', { name: tab }).tap();
      if (tab === 'Inputs') await page.fill('#examples-form #param-image', 'nginx:1.29');
      await sound(tab);
      await page.screenshot({ path: `test-results/screens/builder-${name}-${tab.toLowerCase()}.png`, fullPage: true });
    }
    await page.getByRole('tab', { name: 'Output' }).tap();
    await expect(page.locator('#preview-editor')).toContainText('kind: Service');
    await page.tap('#save-btn');
    await expect(page.locator('#save-status')).toContainText('Saved');
    await expect(page).toHaveURL(/\?id=.*#output$/);
    await page.getByRole('tab', { name: 'History' }).tap();
    await expect(page.locator('#history-tbody tr')).toHaveCount(1);
    await sound('history of a saved template');
    await context.close();
  });
}
