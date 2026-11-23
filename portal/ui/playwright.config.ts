import { defineConfig } from '@playwright/test';

// Browser tests against the real portal (Go server + built UI), started here.
//   npm run test:e2e           (builds the UI first; needs Postgres)
// The server runs in dev mode against E2E_DATABASE_URL (default: the local
// kintsugi_e2e database: docker exec kintsugi-postgres createdb -U kintsugi kintsugi_e2e).
const port = Number(process.env.E2E_PORT ?? 9594);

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
    command: 'go run ./cmd/server',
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
      DATABASE_URL:
        process.env.E2E_DATABASE_URL ?? 'postgres://kintsugi:localdevpassword@localhost:5432/kintsugi_e2e?sslmode=disable',
    },
  },
});
