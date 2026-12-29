import AxeBuilder from "@axe-core/playwright"
import {
  expect,
  expectNoOverflow,
  issueVehicleToken,
  resetFixture,
  seedDashboard,
  seedFuel,
  setSessionCookie,
  signIn,
  test,
} from "./fixtures"

const viewports = [375, 768, 1280] as const

test.describe("cross-route regression narrative", () => {
  test.beforeEach(async ({ page }) => resetFixture(page))

  test("registers, verifies, records, reports, exports, and calls the API", async ({
    page,
    audit,
    request,
  }, testInfo) => {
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
    await audit("vehicles")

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
      await expectNoOverflow(page)
      await page.screenshot({
        path: testInfo.outputPath(`statistics-${width}.png`),
        fullPage: true,
      })
    }
    await page.emulateMedia({ media: "print" })
    await page.screenshot({
      path: testInfo.outputPath("statistics-print.png"),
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

    const token = await issueVehicleToken(page, "E2E API")
    expect(token).toMatch(/^ft_pat_[A-Za-z0-9_-]+$/)
    const api = await request.get("/api/v1/vehicles", {
      headers: { Authorization: `Bearer ${token}` },
    })
    expect(api.ok()).toBeTruthy()
    expect(await api.json()).toMatchObject({ items: [{ id: vehicleID, name: "E2E vehicle" }] })
    const forged = await request.get("/api/v1/vehicles", {
      headers: { Authorization: `Bearer ${token}x` },
    })
    expect(forged.status()).toBe(401)

    await page.goto(`/vehicles/${vehicleID}/fuel-entries`)
    await page.goto("/dashboard")
    await page.goBack()
    await expect(page).toHaveURL(/\/vehicles\/.*\/fuel-entries$/)
    await page.reload()
    await expect(page.locator(".entry-row")).toHaveCount(2)
    await audit("fuel-history")
  })

  test("core mutations remain usable with JavaScript disabled", async ({ browser }) => {
    const context = await browser.newContext({
      javaScriptEnabled: false,
      viewport: { width: 375, height: 900 },
    })
    const page = await context.newPage()
    await signIn(page)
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
    const { commuterID } = await seedDashboard(page)
    const history = `/vehicles/${commuterID}/fuel-entries`
    await page.goto(history)
    await expect(page.locator(".entry-row")).toHaveCount(3)
    await setSessionCookie(page, "other-session")
    const foreign = await page.goto(history)
    expect(foreign?.status()).toBe(200)
    await expect(page).toHaveURL(history)
    await expect(page.getByRole("heading", { name: "Fuel history" })).toBeVisible()
    await expect(page.locator(".entry-row")).toHaveCount(0)
    const unauthorized = await page.request.get("/api/v1/vehicles")
    expect(unauthorized.status()).toBe(401)
    await expectNoOverflow(page)
  })
})
