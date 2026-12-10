import { defineConfig } from '@playwright/test';
import { readFileSync } from 'node:fs';

/** The local Compose database's password: POSTGRES_PASSWORD, else portal/.env (gitignored). */
function localDbPassword(): string {
  if (process.env.POSTGRES_PASSWORD) return process.env.POSTGRES_PASSWORD;
  try {
    const env = readFileSync(new URL('../.env', import.meta.url), 'utf8');
    const line = env.split('\n').find((l) => l.startsWith('POSTGRES_PASSWORD='));
    if (line) return line.slice('POSTGRES_PASSWORD='.length).trim();
  } catch {
    // no portal/.env: fall through
  }
  throw new Error('Set POSTGRES_PASSWORD in portal/.env (or E2E_DATABASE_URL) to run the browser tests');
}

// Browser tests against the real portal (Go server + built UI), started here.
//   npm run test:e2e           (builds the UI first; needs Postgres)
// The server runs in dev mode against E2E_DATABASE_URL (default: the local
// Compose database kintsugi_e2e, with POSTGRES_PASSWORD from portal/.env; create
// it once: docker exec kintsugi-postgres createdb -U kintsugi kintsugi_e2e).
const port = Number(process.env.E2E_PORT ?? 9594);

// In CI the server logs every request (LOG_REQUESTS), and its output goes to a
// file the e2e job uploads when a test fails, so a stuck request shows whether it
// reached the server. Locally the server runs as before. Paths are relative to portal/.
const serverCommand = process.env.CI
  ? 'mkdir -p ui/e2e-logs && exec go run ./cmd/server > ui/e2e-logs/server.log 2>&1'
  : 'go run ./cmd/server';

export default defineConfig({
  testDir: 'e2e',
  workers: 1, // tests share one server and database
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL: `http://localhost:${port}`,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: serverCommand,
    cwd: '..',
    url: `http://localhost:${port}/healthz`,
    timeout: 180_000,
    reuseExistingServer: false,
    env: {
      KINTSUGI_DEV_MODE: 'true',
      DEV_BYPASS_2FA: 'true',
      PORT: String(port),
      PUBLIC_URL: `http://localhost:${port}`,
      KINTSUGI_REPO_ROOT: '..',
      ...(process.env.CI ? { LOG_REQUESTS: 'true' } : {}),
      DATABASE_URL:
        process.env.E2E_DATABASE_URL ??
        `postgres://kintsugi:${encodeURIComponent(localDbPassword())}@localhost:5432/kintsugi_e2e?sslmode=disable`,
    },
  },
});
