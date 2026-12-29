import { spawnSync } from "node:child_process"
import { mkdirSync } from "node:fs"

import { defineConfig } from "@playwright/test"

const e2ePort = process.env["E2E_PORT"] ?? "4195"
const showcasePort = process.env["SHOWCASE_PORT"] ?? "4173"
const outputDir = process.env["E2E_OUTPUT_DIR"] ?? "test-results"
mkdirSync(outputDir, { recursive: true })

const e2eBaseURL = process.env["E2E_BASE_URL"] ?? `http://127.0.0.1:${e2ePort}`
const showcaseBaseURL = process.env["SHOWCASE_BASE_URL"] ?? `http://127.0.0.1:${showcasePort}`
const hasGo = spawnSync("go", ["version"], { stdio: "ignore" }).status === 0
const e2eServerCommand =
  process.env["E2E_SERVER_COMMAND"] ??
  (hasGo
    ? `E2E_ADDR=127.0.0.1:${e2ePort} go run ./tests/e2e/server`
    : `docker run --rm --network host -e E2E_ADDR=127.0.0.1:${e2ePort} -v "${process.cwd()}:/workspace" -w /workspace -v fueltracker-go-mod:/go/pkg/mod -v fueltracker-go-build:/root/.cache/go-build golang:1.27.5-bookworm go run ./tests/e2e/server`)
const showcaseServerCommand =
  process.env["SHOWCASE_SERVER_COMMAND"] ??
  `SHOWCASE_PORT=${showcasePort} node tests/e2e/serve-built.mjs`

// biome-ignore lint/style/noDefaultExport: Playwright discovers configuration through the default export.
export default defineConfig({
  testDir: "./tests/e2e",
  timeout: 60_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  forbidOnly: true,
  retries: process.env["CI"] ? 2 : 0,
  outputDir,
  use: {
    baseURL: e2eBaseURL,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
  reporter: [["list"], ["json", { outputFile: `${outputDir}/playwright.json` }]],
  webServer: [
    {
      command: e2eServerCommand,
      url: `${e2eBaseURL}/health/live`,
      reuseExistingServer: false,
      timeout: 300_000,
    },
    {
      command: showcaseServerCommand,
      url: `${showcaseBaseURL}/`,
      reuseExistingServer: false,
      timeout: 120_000,
    },
  ],
  projects: [
    {
      name: "chromium",
      testIgnore: "**/showcase.spec.ts",
      use: { browserName: "chromium", baseURL: e2eBaseURL },
    },
    {
      name: "chromium-reduced-motion",
      testIgnore: "**/showcase.spec.ts",
      use: { browserName: "chromium", baseURL: e2eBaseURL, reducedMotion: "reduce" },
    },
    {
      name: "chromium-forced-colors",
      testIgnore: "**/showcase.spec.ts",
      use: { browserName: "chromium", baseURL: e2eBaseURL, forcedColors: "active" },
    },
    {
      name: "showcase",
      testMatch: "**/showcase.spec.ts",
      use: { browserName: "chromium", baseURL: showcaseBaseURL },
    },
  ],
})
