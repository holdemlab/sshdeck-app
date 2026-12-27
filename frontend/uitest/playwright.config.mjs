import { defineConfig } from '@playwright/test';

// The browser is the installed Google Chrome with a fresh temporary profile.
// Every test starts its own app process (fixtures.mjs), so tests share no
// state and run in parallel.
const common = { channel: 'chrome', headless: true, locale: 'en-US', colorScheme: 'dark' };

export default defineConfig({
  testDir: '.',
  testMatch: '*.spec.mjs',
  outputDir: './test-results',
  fullyParallel: true,
  workers: 6,
  retries: 0,
  forbidOnly: true,
  maxFailures: 8,
  timeout: 30_000,
  expect: { timeout: 8_000 },
  reporter: [['dot']],
  use: { actionTimeout: 8_000, trace: 'off' },
  projects: [
    { name: 'desktop', use: { ...common, viewport: { width: 1280, height: 800 } } },
    { name: 'phone', use: { ...common, viewport: { width: 393, height: 851 }, hasTouch: true, isMobile: true } },
  ],
});
