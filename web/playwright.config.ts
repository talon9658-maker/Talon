import { defineConfig, devices } from "@playwright/test"

const port = Number(process.env.TALON_E2E_PORT ?? 18770)
const baseURL = process.env.TALON_E2E_URL ?? `http://127.0.0.1:${port}`

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: process.env.TALON_E2E_URL
    ? undefined
    : {
        command: "node e2e/start-server.mjs",
        url: `${baseURL}/api/v1/health`,
        reuseExistingServer: !process.env.CI,
        timeout: 120_000,
        env: { TALON_E2E_PORT: String(port) },
      },
})
