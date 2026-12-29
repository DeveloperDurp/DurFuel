import {
  expect,
  expectNoOverflow,
  expectNoSeriousA11yViolations,
  seedDashboard,
  test,
} from "./fixtures"

test("vehicle statistics stays accessible and leak-free across HTMX swaps", async ({
  page,
}, testInfo) => {
  test.setTimeout(60_000)
  const { commuterID: vehicleID } = await seedDashboard(page)
  await page.goto(`/vehicles/${vehicleID}/statistics?from=2026-01-01&until=2026-02-01`)
  await expect(page.getByRole("heading", { name: "Vehicle statistics" })).toBeVisible()
  await expect(page.locator("canvas[data-chart]")).toHaveCount(4)
  await expect(page.getByText("No data in this range.").first()).toBeVisible()

  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    await page.screenshot({ path: testInfo.outputPath(`statistics-${width}.png`), fullPage: true })
    await expectNoOverflow(page, 0)
  }

  const swaps = page.locator("form.report-controls")
  await swaps.getByLabel("Until").fill("2026-09-01")
  const ready = page.locator('canvas[data-chart-ready="true"][data-chart-instance]')
  await expect(ready).toHaveCount(4)
  for (let index = 0; index < 20; index += 1) {
    const previous = await page.evaluateHandle(() =>
      Array.from(document.querySelectorAll("canvas[data-chart-instance]")),
    )
    const ids = await previous.evaluate((nodes) =>
      nodes.map((node) => node.getAttribute("data-chart-instance")),
    )
    await swaps.locator("select[name=distance]").selectOption(index % 2 === 0 ? "mi" : "km")
    await swaps.getByRole("button", { name: "Update report" }).click()
    await expect
      .poll(() =>
        previous.evaluate((nodes) =>
          nodes.every(
            (node) =>
              !node.isConnected &&
              !node.hasAttribute("data-chart-ready") &&
              !node.hasAttribute("data-chart-instance"),
          ),
        ),
      )
      .toBe(true)
    await previous.dispose()
    await expect(page.locator("#statistics-report")).toBeVisible()
    await expect(ready).toHaveCount(6)
    const current = await ready.evaluateAll((nodes) =>
      nodes.map((node) => node.getAttribute("data-chart-instance")),
    )
    expect(current.some((id) => ids.includes(id))).toBe(false)
    await expect(
      page.locator(".stat-card", { hasText: "Valid fuel-ups" }).locator(".stat__value"),
    ).toHaveText("1")
  }
  await expect(page.locator("canvas[data-chart]")).toHaveCount(6)
  await page.emulateMedia({ media: "print" })
  await page.screenshot({ path: testInfo.outputPath("statistics-print.png"), fullPage: true })
  await page.emulateMedia({ media: "screen", reducedMotion: "reduce" })
  await page.reload()
  await expect(page.locator('canvas[data-chart][data-chart-ready="true"]').first()).toBeVisible()
  await expectNoSeriousA11yViolations(page)
  await page.getByLabel("Distance unit").focus()
  await expect(page.getByLabel("Distance unit")).toBeFocused()
})
