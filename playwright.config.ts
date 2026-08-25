import { defineConfig } from "@playwright/test"

const evidenceDir =
  process.env["TASK22_EVIDENCE_DIR"] ??
  process.env["TASK20_EVIDENCE_DIR"] ??
  process.env["TASK19_EVIDENCE_DIR"] ??
  ".omo/evidence/start-work/task-19-fix"
const managedServer =
  process.env["TASK22_MANAGED_SERVER"] === "1" || process.env["TASK19_MANAGED_SERVER"] === "1"
const csvRun = process.argv.some((argument) => argument.includes("csv.spec.ts"))
const csvServerCommand = `docker run --rm --network host -v "${process.cwd()}:/workspace" -w /workspace -v fueltracker-go-mod:/go/pkg/mod -v fueltracker-go-build:/root/.cache/go-build golang:1.26 go run ./tests/e2e/server`

// biome-ignore lint/style/noDefaultExport: Playwright discovers configuration through the default export.
export default defineConfig({
  testDir: "./tests/e2e",
  timeout: 30_000,
  fullyParallel: false,
  use: {
    baseURL: process.env["TASK19_BASE_URL"] ?? "http://127.0.0.1:4173",
    trace: "retain-on-failure",
  },
  reporter: [["list"], ["json", { outputFile: `${evidenceDir}/playwright.json` }]],
  ...(managedServer
    ? {}
    : {
        webServer: {
          command: csvRun ? csvServerCommand : "bun run build && node tests/e2e/serve-built.mjs",
          url: "http://127.0.0.1:4173/",
          reuseExistingServer: false,
          timeout: 120_000,
        },
      }),
  projects: [{ name: "chromium", use: { browserName: "chromium" } }],
})
