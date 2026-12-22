import AxeBuilder from "@axe-core/playwright"
import { expect, resetFixture, seedFuel, test } from "./fixtures"

const viewports = [375, 768, 1280] as const

test.describe("Dark theme and CSP-safe switcher", () => {
  test.beforeEach(async ({ page }) => resetFixture(page))

  test("switches themes without CSP violations, persists across reloads, and passes dark-mode axe checks", async ({
    page,
  }) => {
    test.setTimeout(90_000)
    await page.addInitScript(() => {
      document.addEventListener("securitypolicyviolation", (event) => {
        document.documentElement.setAttribute("data-csp-violation", event.violatedDirective)
      })
    })

    const vehicleID = await seedFuel(page)
    for (const [date, dist, volume] of [
      ["2026-08-20T09:00", "12000", "40"],
      ["2026-08-22T09:00", "12550", "38"],
    ] as const) {
      await page.goto(`/vehicles/${vehicleID}/fuel-entries/new`)
      await page.getByLabel("Date and time").fill(date)
      await page.locator('input[name="distance"]').fill(dist)
      await page.getByRole("radio", { name: "Full" }).check()
      await page.locator('input[name="volume"]').fill(volume)
      await page.locator('input[name="unit_price"]').fill("1.80")
      await page.locator('input[name="currency"]').fill("USD")
      await page.getByRole("button", { name: "Save entry" }).click()
      await expect(page).toHaveURL(new RegExp(`/vehicles/${vehicleID}/fuel-entries$`))
    }

    await page.goto("/dashboard")
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible()

    const switcher = page.getByRole("group", { name: "Theme" })
    await expect(switcher).toBeVisible()
    const systemBtn = switcher.getByRole("button", { name: "System" })
    const lightBtn = switcher.getByRole("button", { name: "Light" })
    const darkBtn = switcher.getByRole("button", { name: "Dark" })
    await expect(systemBtn).toHaveAttribute("aria-pressed", "true")

    // Keyboard focus on a selected control must remain visually distinct (including forced-colors).
    const unfocusedOutline = await systemBtn.evaluate((el) => getComputedStyle(el).outlineStyle)
    await lightBtn.focus()
    await page.keyboard.press("Shift+Tab")
    await expect(systemBtn).toBeFocused()
    const focusedOutline = await systemBtn.evaluate((el) => getComputedStyle(el).outlineStyle)
    expect(unfocusedOutline).toBe("none")
    expect(focusedOutline).not.toBe("none")

    // Switch manually to Dark mode and verify persistence across reload.
    await darkBtn.click()
    await expect(darkBtn).toHaveAttribute("aria-pressed", "true")
    expect(
      await page.evaluate(() => ({
        attr: document.documentElement.getAttribute("data-theme"),
        stored: window.localStorage.getItem("fueltracker-theme"),
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        csp: document.documentElement.getAttribute("data-csp-violation"),
      })),
    ).toEqual({ attr: "dark", stored: "dark", canvas: "#111714", csp: null })

    await page.reload()
    expect(
      await page.evaluate(() => ({
        attr: document.documentElement.getAttribute("data-theme"),
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        csp: document.documentElement.getAttribute("data-csp-violation"),
      })),
    ).toEqual({ attr: "dark", canvas: "#111714", csp: null })

    // Verify dashboard, fuel history, and statistics in dark mode across 375, 768, 1280px.
    for (const route of [
      "/dashboard",
      `/vehicles/${vehicleID}/fuel-entries`,
      `/vehicles/${vehicleID}/statistics?from=2026-01-01&until=2026-12-31`,
    ]) {
      await page.goto(route)
      for (const width of viewports) {
        await page.setViewportSize({ width, height: 900 })
        const overflow = await page.evaluate(
          () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
        )
        expect(overflow).toBeLessThanOrEqual(1)
        const report = await new AxeBuilder({ page }).analyze()
        expect(
          report.violations.filter((violation) =>
            ["serious", "critical"].includes(violation.impact ?? ""),
          ),
        ).toEqual([])
      }
    }

    // Verify Chart.js canvas markers & lines repaint live when toggling Light <-> Dark on statistics.
    const countCanvasColor = async (rTarget: number, gTarget: number, bTarget: number) =>
      page.evaluate(
        ({ rTarget: tr, gTarget: tg, bTarget: tb }) => {
          const canvas = document.querySelector<HTMLCanvasElement>('canvas[data-chart="interval"]')
          const ctx = canvas?.getContext("2d")
          if (!canvas || !ctx) return 0
          const data = ctx.getImageData(0, 0, canvas.width, canvas.height).data
          let hits = 0
          for (let i = 0; i < data.length; i += 4) {
            if ((data[i + 3] ?? 0) < 200) continue
            const r = data[i] ?? 0
            const g = data[i + 1] ?? 0
            const b = data[i + 2] ?? 0
            if (Math.abs(r - tr) <= 14 && Math.abs(g - tg) <= 14 && Math.abs(b - tb) <= 14)
              hits += 1
          }
          return hits
        },
        { rTarget, gTarget, bTarget },
      )

    await page.setViewportSize({ width: 1280, height: 900 })
    await expect(page.locator('canvas[data-chart][data-chart-ready="true"]').first()).toBeVisible()
    const isForcedColors = await page.evaluate(
      () => window.matchMedia("(forced-colors: active)").matches,
    )
    await lightBtn.click()
    await expect(lightBtn).toHaveAttribute("aria-pressed", "true")
    expect(
      await page.evaluate(() => ({
        attr: document.documentElement.getAttribute("data-theme"),
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        chart1: getComputedStyle(document.documentElement).getPropertyValue("--chart-1").trim(),
      })),
    ).toEqual({ attr: "light", canvas: "#f8f6f2", chart1: "#136332" })
    if (!isForcedColors) {
      await expect.poll(() => countCanvasColor(19, 99, 50)).toBeGreaterThan(20)
      await expect.poll(() => countCanvasColor(79, 209, 128)).toBe(0)
    }

    // Switch Light -> Dark and confirm markers + series pixels switch cleanly to dark green (#4fd180).
    await darkBtn.click()
    await expect(darkBtn).toHaveAttribute("aria-pressed", "true")
    if (!isForcedColors) {
      await expect.poll(() => countCanvasColor(79, 209, 128)).toBeGreaterThan(20)
      await expect.poll(() => countCanvasColor(19, 99, 50)).toBe(0)
    }

    // Print media must restore light tokens and repaint charts for explicit Dark.
    await page.emulateMedia({ media: "print" })
    expect(
      await page.evaluate(() => ({
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        chart1: getComputedStyle(document.documentElement).getPropertyValue("--chart-1").trim(),
      })),
    ).toEqual({ canvas: "#f8f6f2", chart1: "#136332" })
    if (!isForcedColors) {
      await expect.poll(() => countCanvasColor(19, 99, 50)).toBeGreaterThan(20)
      await expect.poll(() => countCanvasColor(79, 209, 128)).toBe(0)
    }
    await page.emulateMedia({ media: "screen" })

    // Return to System with prefers-color-scheme: dark and verify both dark screen and light print reset.
    await page.emulateMedia({ colorScheme: "dark" })
    await systemBtn.click()
    await expect(systemBtn).toHaveAttribute("aria-pressed", "true")
    expect(
      await page.evaluate(() => ({
        attr: document.documentElement.getAttribute("data-theme"),
        stored: window.localStorage.getItem("fueltracker-theme"),
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        chart1: getComputedStyle(document.documentElement).getPropertyValue("--chart-1").trim(),
        csp: document.documentElement.getAttribute("data-csp-violation"),
      })),
    ).toEqual({
      attr: null,
      stored: null,
      canvas: "#111714",
      chart1: "#4fd180",
      csp: null,
    })
    await page.emulateMedia({ media: "print", colorScheme: "dark" })
    expect(
      await page.evaluate(() => ({
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        chart1: getComputedStyle(document.documentElement).getPropertyValue("--chart-1").trim(),
      })),
    ).toEqual({ canvas: "#f8f6f2", chart1: "#136332" })
    if (!isForcedColors) {
      await expect.poll(() => countCanvasColor(19, 99, 50)).toBeGreaterThan(20)
      await expect.poll(() => countCanvasColor(79, 209, 128)).toBe(0)
    }
    await page.emulateMedia({ media: "screen", colorScheme: "light" })
  })

  test("honors prefers-color-scheme: dark and hides JS switcher when JavaScript is disabled", async ({
    browser,
    baseURL,
  }) => {
    const context = await browser.newContext({
      javaScriptEnabled: false,
      colorScheme: "dark",
      viewport: { width: 375, height: 900 },
    })
    const page = await context.newPage()
    await page.goto(`${baseURL ?? "http://127.0.0.1:4195"}/login`)
    expect(
      await page.evaluate(() => ({
        canvas: getComputedStyle(document.documentElement).getPropertyValue("--canvas").trim(),
        switcherDisplay: getComputedStyle(document.querySelector(".theme-switcher") as HTMLElement)
          .display,
      })),
    ).toEqual({ canvas: "#111714", switcherDisplay: "none" })
    await context.close()
  })
})
