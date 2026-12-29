import { defineConfig } from '@playwright/test';

// Runs the real app: the backend from its sources and the built UI behind server.mjs, on their own ports and
// database. That database must exist, the backend creates its tables and the admin/admin account.
const apiPort = 3100;
const baseURL = 'http://127.0.0.1:4100';

export default defineConfig({
  testDir: 'e2e',
  forbidOnly: !!process.env['CI'],
  retries: process.env['CI'] ? 1 : 0,
  workers: 1, // every test uses the same account
  reporter: process.env['CI'] ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    trace: 'retain-on-failure',
    // The app starts in French without a stored language
    storageState: { cookies: [], origins: [{ origin: baseURL, localStorage: [{ name: 'purch_lang', value: 'en' }] }] },
  },
  webServer: [
    {
      command: 'go run .',
      cwd: '../backend',
      url: `http://127.0.0.1:${apiPort}/api/v1/health`,
      timeout: 180_000, // compiles first
      env: {
        PURCH_SERVER_HOST: '127.0.0.1',
        PURCH_SERVER_PORT: String(apiPort),
        PURCH_APP_BASE_URL: baseURL, // where a single sign-on ends
        PURCH_POSTGRES_DBNAME: 'purch_e2e',
        PURCH_LOGGER_LEVEL: 'warn',
        PURCH_FX_ENABLED: 'false', // no call to the public exchange rate API
        PURCH_RATE_LIMIT_ENABLED: 'false', // each test logs in, all from one address
      },
    },
    {
      command: 'node server.mjs',
      url: baseURL,
      env: { PORT: '4100', API_PROXY_TARGET: `http://127.0.0.1:${apiPort}` },
    },
  ],
});
