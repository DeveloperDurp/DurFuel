import { defineConfig } from "@playwright/test"

const evidenceDir = process.env["TASK24_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-24-fix2"

// biome-ignore lint/style/noDefaultExport: Playwright discovers configuration through the default export.
export default defineConfig({
  testDir: "./tests/e2e",
  timeout: 30_000,
  fullyParallel: false,
  use: { baseURL: "http://127.0.0.1:4184" },
  reporter: [["list"], ["json", { outputFile: `${evidenceDir}/playwright.json` }]],
  webServer: {
    command: "bun run build && E2E_ADDR=127.0.0.1:4184 go run ./tests/e2e/server",
    url: "http://127.0.0.1:4184/health/live",
    reuseExistingServer: false,
    timeout: 120_000,
  },
  projects: [{ name: "chromium", use: { browserName: "chromium" } }],
})
