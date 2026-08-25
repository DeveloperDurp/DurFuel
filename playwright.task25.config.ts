import { spawnSync } from "node:child_process"
import { mkdirSync } from "node:fs"

import { defineConfig } from "@playwright/test"

const port = process.env["TASK25_PORT"] ?? "4195"
const evidenceDir = process.env["TASK25_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-25-fix"
mkdirSync(evidenceDir, { recursive: true })
const hasGo = spawnSync("go", ["version"], { stdio: "ignore" }).status === 0
const serverCommand =
  process.env["TASK25_SERVER_COMMAND"] ??
  (hasGo
    ? `E2E_ADDR=127.0.0.1:${port} go run ./tests/e2e/server`
    : `docker run --rm --network host -e E2E_ADDR=127.0.0.1:${port} -v "${process.cwd()}:/workspace" -w /workspace -v fueltracker-go-mod:/go/pkg/mod -v fueltracker-go-build:/root/.cache/go-build golang:1.26 go run ./tests/e2e/server`)

// biome-ignore lint/style/noDefaultExport: Playwright discovers configuration through the default export.
export default defineConfig({
  testDir: "./tests/e2e",
  testMatch: process.env["TASK25_TEST_MATCH"] ?? "**/*.spec.ts",
  testIgnore: "**/showcase.spec.ts",
  timeout: 60_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  forbidOnly: true,
  retries: process.env["CI"] ? 2 : 0,
  outputDir: `${evidenceDir}/test-results`,
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
  reporter: [["list"], ["json", { outputFile: `${evidenceDir}/playwright.json` }]],
  webServer: {
    command: serverCommand,
    url: `http://127.0.0.1:${port}/health/live`,
    reuseExistingServer: false,
    timeout: 300_000,
  },
  projects: [
    { name: "chromium", use: { browserName: "chromium" } },
    { name: "chromium-reduced-motion", use: { browserName: "chromium", reducedMotion: "reduce" } },
    { name: "chromium-forced-colors", use: { browserName: "chromium", forcedColors: "active" } },
  ],
})
