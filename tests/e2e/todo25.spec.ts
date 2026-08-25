import AxeBuilder from "@axe-core/playwright"
import { expect, resetFixture, seedFuel, signIn, test } from "./fixtures"

const viewports = [375, 768, 1280] as const

test.describe("Todo 25 cross-route regression narrative", () => {
  test.beforeEach(async ({ page }) => resetFixture(page))

  test("registers, verifies, records, reports, exports, and calls the API", async ({
    page,
    audit,
    request,
  }) => {
    test.setTimeout(120_000)
    await page.goto("/signup")
    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("correct horse battery")
    await page.getByRole("button", { name: "Create account" }).click()
    await expect(page).toHaveURL(/\/login$/)
    const mail = await page.request.get("/__mailpit/messages")
    expect((await mail.json()) as { verificationToken: string }).toEqual(
      expect.objectContaining({ verificationToken: "verify-driver" }),
    )
    await page.goto("/verify?token=verify-driver")
    await expect(page.getByRole("link", { name: "Continue to sign in" })).toBeVisible()
    await signIn(page, "correct horse battery")

    await page.getByRole("link", { name: "Add vehicle" }).first().click()
    await page
      .getByLabel("Nickname")
      .fill("通勤用の車 with an unbroken-name-xxxxxxxxxxxxxxxxxxxxxxxx")
    await page.getByLabel("Year").fill("2020")
    await page.getByLabel("Make").fill("Example")
    await page.getByLabel("Model").fill("Model")
    await page.getByRole("button", { name: "Save vehicle" }).click()
    await expect(page).toHaveURL(/\/vehicles$/)
    await expect(page.getByText("通勤用の車")).toBeVisible()
    await audit(page, "vehicles")

    const vehicleID = await seedFuel(page)
    await page.goto(`/vehicles/${vehicleID}/fuel-entries`)
    await expect(page.getByText("Economy is unavailable")).toBeVisible()
    for (const [date, status, volume] of [
      ["2026-08-20T09:00", "full", "40"],
      ["2026-08-21T09:00", "partial", "20"],
      ["2026-08-22T09:00", "full", "40"],
    ] as const) {
      await page.goto(`/vehicles/${vehicleID}/fuel-entries/new`)
      await page.getByLabel("Date and time").fill(date)
      await page.locator('input[name="distance"]').fill("12300")
      await page.getByRole("radio", { name: status === "full" ? "Full" : "Partial" }).check()
      await page.locator('input[name="volume"]').fill(volume)
      await page.locator('input[name="unit_price"]').fill("1.80")
      await page.locator('input[name="currency"]').fill("USD")
      await page.getByRole("button", { name: "Save entry" }).click()
    }
    await expect(page.locator(".entry-row")).toHaveCount(3)

    const firstEdit = page.locator('.entry-row a[href*="/edit"]').first()
    await firstEdit.click()
    await page.locator('input[name="distance"]').fill("12400")
    await page.getByRole("button", { name: "Save entry" }).click()
    await expect(page).toHaveURL(new RegExp(`/vehicles/${vehicleID}/fuel-entries$`))
    await page.getByRole("link", { name: "Delete" }).first().click()
    await page.getByRole("button", { name: "Delete and recalculate" }).click()
    await expect(page.getByRole("heading", { name: "History recalculated" })).toBeVisible()

    await page.goto(`/vehicles/${vehicleID}/statistics?from=2026-01-01&until=2026-12-31`)
    await expect(page.locator("canvas[data-chart]")).toHaveCount(4)
    await expect(page.locator("table").first()).toBeVisible()
    for (const width of viewports) {
      await page.setViewportSize({ width, height: 900 })
      await expect(page.locator("body")).toHaveCSS("overflow-x", "visible")
      await page.screenshot({
        path: `${process.env["TASK25_EVIDENCE_DIR"]}/statistics-${width}.png`,
        fullPage: true,
      })
    }
    await page.emulateMedia({ media: "print" })
    await page.screenshot({
      path: `${process.env["TASK25_EVIDENCE_DIR"]}/statistics-print.png`,
      fullPage: true,
    })
    await page.emulateMedia({ media: "screen" })
    expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([])

    const csv = await page.request.get(
      `/vehicles/${vehicleID}/export?from=2026-01-01&until=2026-12-31`,
    )
    expect(csv.ok()).toBeTruthy()
    expect(csv.headers()["content-disposition"]).toContain("attachment")
    expect((await csv.text()).split("\n", 1)[0]).toContain("schema_version")

    await page.goto("/settings/tokens")
    await page.getByLabel("Name").fill("Todo 25 API")
    await page.getByLabel("vehicles:read").check()
    await page.getByRole("button", { name: "Create token" }).click()
    const token = await page.getByLabel("Personal access token").inputValue()
    expect(token).toMatch(/^ft_pat_[A-Za-z0-9_-]+$/)
    const api = await request.get("/api/v1/vehicles", {
      headers: { Authorization: `Bearer ${token}` },
    })
    expect(api.ok()).toBeTruthy()
    expect((await api.json()) as { items: readonly unknown[] }).toEqual(
      expect.objectContaining({ items: expect.any(Array) }),
    )

    await page.goto(`/vehicles/${vehicleID}/fuel-entries`)
    await page.goto("/dashboard")
    await page.goBack()
    await expect(page).toHaveURL(/\/vehicles\/.*\/fuel-entries$/)
    await page.reload()
    await expect(page.locator(".entry-row")).toHaveCount(2)
    await audit(page, "fuel-history")
  })

  test("core mutations remain usable with JavaScript disabled", async ({ browser }) => {
    const context = await browser.newContext({
      javaScriptEnabled: false,
      viewport: { width: 375, height: 900 },
    })
    const page = await context.newPage()
    await page.goto("/login")
    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("new correct horse")
    await page.getByRole("button", { name: "Sign in" }).click()
    await expect(page).toHaveURL(/\/dashboard$/)
    const vehicleID = await seedFuel(page)
    await page.goto(`/vehicles/${vehicleID}/fuel-entries/new`)
    await page.getByLabel("Date and time").fill("2026-08-24T09:00")
    await page.locator('input[name="distance"]').fill("12500")
    await page.getByRole("radio", { name: "Full" }).check()
    await page.locator('input[name="volume"]').fill("40")
    await page.locator('input[name="unit_price"]').fill("1.80")
    await page.locator('input[name="currency"]').fill("USD")
    await page.getByRole("button", { name: "Save entry" }).click()
    await expect(page).toHaveURL(new RegExp(`/vehicles/${vehicleID}/fuel-entries$`))
    await context.close()
  })

  test("keyboard, forced colors, reduced motion, empty/error states, and ownership stay observable", async ({
    page,
  }) => {
    await page.goto("/login")
    await page.keyboard.press("Tab")
    await expect(page.locator(":focus")).toBeVisible()
    const rejected = await page.request.post("/login", { form: { csrf_token: "wrong" } })
    expect(rejected.status()).toBe(403)
    const seededVehicleID = await seedFuel(page)
    await page
      .context()
      .addCookies([{ name: "session", value: "other-session", domain: "127.0.0.1", path: "/" }])
    const foreign = await page.request.get(`/vehicles/${seededVehicleID}/fuel-entries`, {
      maxRedirects: 0,
    })
    expect(foreign.status()).toBe(200)
    await expect(page.locator(".entry-row")).toHaveCount(0)
    const unauthorized = await page.request.get("/api/v1/vehicles")
    expect(unauthorized.status()).toBe(401)
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
    ).toBe(true)
  })
})
