import { defineConfig } from '@playwright/test';

// Browser tests for the public demo: the static build in dist-demo (npm run
// build:demo, with the recordings from cmd/kintsugi-demo in dist-demo/demo-api),
// served as GitHub Pages serves it. No portal, no database.
//   npx playwright test -c playwright.demo.config.ts
const port = Number(process.env.DEMO_E2E_PORT ?? 9595);

export default defineConfig({
  testDir: 'e2e-demo',
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? 'github' : 'list',
  use: {
    baseURL: `http://localhost:${port}`,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: `node e2e-demo/serve.mjs ${process.env.DEMO_DIST ?? 'dist-demo'} ${port}`,
    url: `http://localhost:${port}/demo-api/manifest.json`,
    reuseExistingServer: false,
  },
});
