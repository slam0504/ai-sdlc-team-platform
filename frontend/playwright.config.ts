import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  globalSetup: './e2e/global-setup.ts',
  timeout: 90_000,
  fullyParallel: false,
  workers: 1,
  retries: 0,
  use: {
    browserName: 'chromium',
    headless: true,
  },
  reporter: process.env.PLAYWRIGHT_JUNIT_OUTPUT_NAME
    ? [['junit', { outputFile: process.env.PLAYWRIGHT_JUNIT_OUTPUT_NAME }]]
    : [['list']],
});
