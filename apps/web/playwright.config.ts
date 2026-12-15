import { defineConfig } from '@playwright/test';

const { WEB_ORIGIN, E2E_OUTPUT_DIR, CHROMIUM_PATH, E2E_CERT_SPKI } = process.env;
const localHTTP = process.env.WEB_TEST_LOCAL_HTTP === '1';
const validOrigin = localHTTP ? /^http:\/\/localhost:\d+$/.test(WEB_ORIGIN ?? '') : /^https:\/\/127\.0\.0\.1:\d+$/.test(WEB_ORIGIN ?? '') && !!E2E_CERT_SPKI;
if (!WEB_ORIGIN || !validOrigin || !E2E_OUTPUT_DIR || !CHROMIUM_PATH) {
  throw new Error('Use bash apps/web/scripts/test-live.sh to provision an isolated local environment.');
}

export default defineConfig({
  testDir: './e2e',
  testMatch: '**/*.spec.ts',
  outputDir: E2E_OUTPUT_DIR,
  preserveOutput: 'never',
  reporter: 'list',
  workers: 1,
  retries: 0,
  forbidOnly: true,
  timeout: 45_000,
  expect: { timeout: 8_000 },
  use: {
    baseURL: WEB_ORIGIN,
    browserName: 'chromium',
    // Trust this run's ephemeral key, not every invalid certificate Chromium encounters.
    launchOptions: { executablePath: CHROMIUM_PATH, args: localHTTP ? [] : [`--ignore-certificate-errors-spki-list=${E2E_CERT_SPKI}`] },
    viewport: { width: 1440, height: 900 },
    locale: 'zh-CN',
    trace: 'off',
    video: 'off',
    screenshot: 'off',
  },
});
