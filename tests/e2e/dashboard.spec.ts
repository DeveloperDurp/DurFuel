import AxeBuilder from "@axe-core/playwright"
import { expect, resetFixture, test } from "./fixtures"

const viewports = [375, 768, 1280] as const

test.describe("dashboard per-vehicle metrics and recent activity", () => {
  test.beforeEach(async ({ page }) => resetFixture(page))

  test("renders per-vehicle fuel metrics, edge states, and recent activity cleanly across viewports", async ({
    page,
  }, testInfo) => {
    const seed = await page.request.get("/__e2e/seed-dashboard")
    expect(seed.ok()).toBeTruthy()
    await page
      .context()
      .addCookies([{ name: "session", value: "e2e-session", domain: "127.0.0.1", path: "/" }])

    await page.goto("/dashboard")
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible()

    // Account summary strip (scoped to each stat card value)
    const summaryStrip = page.getByRole("region", { name: "Account summary" })
    await expect(
      summaryStrip
        .locator("article.stat-card", { hasText: "Active vehicles" })
        .locator(".stat__value"),
    ).toHaveText("3")
    await expect(
      summaryStrip
        .locator("article.stat-card", { hasText: "Recorded fill-ups" })
        .locator(".stat__value"),
    ).toHaveText("4")
    await expect(
      summaryStrip
        .locator("article.stat-card", { hasText: "Latest activity" })
        .locator(".stat__value"),
    ).toHaveText("24 Aug 2026")

    // Vehicle 1: closed full-fill chain (baseline + partial + full)
    const commuterCard = page.locator("article.vehicle-card", { hasText: "Daily Commuter" })
    await expect(commuterCard).toContainText("24 Aug 2026")
    await expect(commuterCard).toContainText("28420 mi")
    await expect(commuterCard).toContainText("27.83 mi/US gal")

    // Vehicle 2: trip-mode baseline only
    const vanCard = page.locator("article.vehicle-card", { hasText: "Workshop Van" })
    await expect(vanCard).toContainText("22 Aug 2026")
    await expect(vanCard).toContainText("Latest trip")
    await expect(vanCard).toContainText("420 km")
    await expect(vanCard).toContainText("Baseline only")

    // Vehicle 3: zero fill-ups
    const hatchCard = page.locator("article.vehicle-card", { hasText: "Weekend Hatch" })
    await expect(hatchCard).toContainText("No fill-ups yet")

    // Recent activity panel with separate currencies
    const recentSection = page.getByRole("region", { name: "Recent activity" })
    await expect(recentSection).toBeVisible()
    await expect(recentSection.locator(".entry-row")).toHaveCount(4)
    await expect(recentSection).toContainText("3.49 USD / unit")
    await expect(recentSection).toContainText("1.82 EUR / unit")

    // Responsive overflow and accessibility checks at 375px, 768px, and 1280px
    for (const width of viewports) {
      await page.setViewportSize({ width, height: 900 })
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth + 1,
      )
      expect(overflow).toBe(true)
      const axe = await new AxeBuilder({ page }).analyze()
      expect(
        axe.violations.filter((violation) =>
          ["critical", "serious"].includes(violation.impact ?? ""),
        ),
      ).toEqual([])
      await page.screenshot({
        path: testInfo.outputPath(`dashboard-metrics-${width}.png`),
        fullPage: true,
      })
    }
  })

  test("wraps long unbroken vehicle nicknames in recent activity at 375px with 44px link target", async ({
    page,
  }) => {
    const seed = await page.request.get("/__e2e/seed-dashboard-long")
    expect(seed.ok()).toBeTruthy()
    await page
      .context()
      .addCookies([{ name: "session", value: "e2e-session", domain: "127.0.0.1", path: "/" }])

    await page.setViewportSize({ width: 375, height: 900 })
    await page.goto("/dashboard")

    const recentSection = page.getByRole("region", { name: "Recent activity" })
    const vehicleLink = recentSection.getByRole("link", {
      name: "FleetMaintenanceWorkshopEmergencyResponseVehicle0042",
    })
    await expect(vehicleLink).toBeVisible()

    const box = await vehicleLink.boundingBox()
    expect(box).not.toBeNull()
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44)
    expect(box?.width ?? 0).toBeGreaterThanOrEqual(44)
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(375)

    const noOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth + 1,
    )
    expect(noOverflow).toBe(true)
  })
})
