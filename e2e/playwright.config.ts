import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  timeout: 30_000,
  workers: 1,
  forbidOnly: !!process.env.CI,
  use: {
    baseURL: 'http://localhost:8094',
    trace: 'retain-on-failure',
    launchOptions: { executablePath: process.env.CHROMIUM_PATH || undefined },
  },
  projects: [{ name: 'desktop', use: devices['Desktop Chrome'] }],
  webServer: {
    command: '../homecloud serve',
    url: 'http://localhost:8094/healthz',
    env: {
      HOMECLOUD_LISTEN_ADDR: '127.0.0.1:8094',
      HOMECLOUD_ORIGIN: 'http://localhost:8094',
      HOMECLOUD_SHARE_ORIGIN: 'https://share.example.test',
      HOMECLOUD_MAX_FILE_BYTES: '1000000',
    },
  },
})
