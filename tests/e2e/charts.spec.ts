import { mkdirSync } from "node:fs"
import { AxeBuilder } from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

const evidenceDir = process.env["TASK21_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-21"
mkdirSync(evidenceDir, { recursive: true })
const sessionCookie = { name: "session", value: "e2e-session", domain: "127.0.0.1", path: "/" }

test("vehicle statistics stays accessible and leak-free across HTMX swaps", async ({ page }) => {
  test.setTimeout(60_000)
  const errors: string[] = []
  page.on("console", (message) => {
    if (message.type() === "error") errors.push(message.text())
  })
  const seed = await page.request.get("/__e2e/seed-fuel")
  expect(seed.ok()).toBe(true)
  const vehicleID = ((await seed.json()) as { vehicleID: string }).vehicleID
  await page.context().addCookies([sessionCookie])
  await page.goto(`/vehicles/${vehicleID}/statistics?from=2026-01-01&until=2026-02-01`)
  await expect(page.getByRole("heading", { name: "Vehicle statistics" })).toBeVisible()
  await expect(page.locator("canvas[data-chart]")).toHaveCount(4)
  await expect(page.getByText("No data in this range.").first()).toBeVisible()

  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    await page.screenshot({ path: `${evidenceDir}/statistics-${width}.png`, fullPage: true })
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
    ).toBe(true)
  }

  const swaps = page.locator("form.report-controls")
  for (let index = 0; index < 20; index += 1) {
    await swaps.locator("select[name=distance]").selectOption(index % 2 === 0 ? "mi" : "km")
    await swaps.getByRole("button", { name: "Update report" }).click()
    await expect(page.locator("#statistics-report")).toBeVisible()
  }
  expect(await page.locator("canvas[data-chart]").count()).toBe(4)
  await page.emulateMedia({ media: "print" })
  await page.screenshot({ path: `${evidenceDir}/statistics-print.png`, fullPage: true })
  await page.emulateMedia({ media: "screen", reducedMotion: "reduce" })
  await page.reload()
  await expect(page.locator('canvas[data-chart][data-chart-ready="true"]').first()).toBeVisible()
  const axe = await new AxeBuilder({ page }).analyze()
  expect(
    axe.violations.filter((item) => ["serious", "critical"].includes(item.impact ?? "")),
  ).toEqual([])
  await page.getByLabel("Distance unit").focus()
  await expect(page.getByLabel("Distance unit")).toBeFocused()
  expect(errors).toEqual([])
})
