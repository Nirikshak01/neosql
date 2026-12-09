import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./tests",
  timeout: 30_000,
  use: {
    baseURL: "http://127.0.0.1:7777",
    headless: true,
  },
  webServer: {
    command: "../ember demo --no-open --port 7777",
    url: "http://127.0.0.1:7777/api/health",
    reuseExistingServer: !process.env.CI,
    timeout: 20_000,
  },
});
