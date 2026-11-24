import { expect, type Page } from '@playwright/test';

// The bootstrap admin in dev mode (DEV_BYPASS_2FA accepts 000000).
export const ADMIN = { email: 'admin@kintsugi.local', password: 'kintsugi-dev', totp: '000000' };

/** Signs in through the API; the session cookie is shared with the page. */
export async function signIn(page: Page, who = ADMIN): Promise<void> {
  const res = await page.request.post('/api/v1/auth/login', { data: who });
  expect(res.ok(), `login failed: ${res.status()}`).toBeTruthy();
}

/**
 * Collects JavaScript errors, console errors and failed requests on a page;
 * call the returned function at the end of a test to assert there were none.
 * allow lists expected ones (e.g. a 409 the test provokes on purpose).
 */
export function watchForErrors(page: Page, allow: RegExp[] = []): () => void {
  const errors: string[] = [];
  page.on('pageerror', (err) => errors.push(`page error: ${err.message}`));
  page.on('console', (msg) => {
    if (msg.type() === 'error') errors.push(`console: ${msg.text()}`);
  });
  page.on('response', (res) => {
    const url = new URL(res.url());
    // Google Fonts may be blocked offline; it isn't part of the portal.
    if (res.status() >= 400 && !url.hostname.includes('fonts.g')) errors.push(`HTTP ${res.status()} ${url.pathname}`);
  });
  return () => {
    const unexpected = errors.filter((e) => !allow.some((re) => re.test(e)));
    expect(unexpected, unexpected.join('\n')).toEqual([]);
  };
}
