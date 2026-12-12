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
    const inScroller = (el: Element) => Boolean(el.closest('.net-scroll, pre, .policy-yaml, .label-table, .monaco-editor'));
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

test('phones: the template composer and block editor are view-only', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 390, height: 844 });
  const blocks = await (await page.request.get('/api/v1/template-blocks')).json();
  await page.goto(`/templates/blocks/edit?id=${blocks.blocks[0].id}`);
  await expect(page.locator('#readonly-note')).toContainText('needs a wider screen');
  await expect(page.locator('#save-btn')).toBeHidden();
  await page.goto('/templates/edit');
  await expect(page.locator('#readonly-note')).toContainText('needs a wider screen');
});
