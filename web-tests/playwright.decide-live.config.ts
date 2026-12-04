import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './tests',
  testMatch: ['decide*.spec.ts'],
  testIgnore: ['decide-annotations-api.spec.ts', 'decide-takk-api.spec.ts'],
  workers: 1,
  reporter: 'list',
  use: { trace: 'retain-on-failure' },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'] } },
    { name: 'phone', use: { ...devices['iPhone 14 Pro'], defaultBrowserType: 'chromium' } },
  ],
});
