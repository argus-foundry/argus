import { defineConfig } from '@playwright/test';

const port = Number(process.env.ARGUS_DECIDE_TEST_PORT || 17749);
const takkPort = port + 30;
const server = process.env.ARGUS_DECIDE_TEST_SERVER || 'go run ../cmd/argus-test-server';
const browsers = ['chromium', 'webkit'] as const;

export default defineConfig({
  testDir: './tests',
  testMatch: ['decide-annotations-api.spec.ts', 'decide-takk-api.spec.ts'],
  workers: 1,
  reporter: 'list',
  use: { baseURL: `http://127.0.0.1:${port}`, trace: 'retain-on-failure' },
  projects: browsers.flatMap(browserName => [1200, 390].map(width => ({
    name: `${browserName}-${width}`,
    use: {
      browserName,
      viewport: { width, height: 844 },
      isMobile: width === 390,
      hasTouch: width === 390,
    },
  }))),
  webServer: [{
    command: `${server} -port ${port} -token test-token`,
    port,
    reuseExistingServer: false,
    timeout: 120_000,
    env: { ARGUS_TEST_DECIDE_FIXTURE: '1' },
  }, {
    command: `${server} -port ${takkPort} -token test-token`,
    port: takkPort,
    reuseExistingServer: false,
    timeout: 120_000,
    env: { ARGUS_TEST_TAKK_DECIDE: '1' },
  }],
});
