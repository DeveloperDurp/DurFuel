import { AxeBuilder } from "@axe-core/playwright"
import type { Page } from "@playwright/test"
import { expect, test } from "@playwright/test"

const sessionCookie = { name: "session", value: "e2e-session", domain: "127.0.0.1", path: "/" }

async function seed(page: Page) {
  const response = await page.request.get("/__e2e/seed-fuel")
  expect(response.ok()).toBe(true)
  const body = (await response.json()) as { vehicleID: string }
  await page.context().addCookies([sessionCookie])
  return body.vehicleID
}

async function openCreate(page: Page, vehicleID: string) {
  await page.goto(`/vehicles/${vehicleID}/fuel-entries/new`)
  await expect(page.getByRole("heading", { name: "Add fuel entry" })).toBeVisible()
}

async function fillEntry(page: Page, date: string, status = "full", tags = "") {
  await page.getByLabel("Date and time").fill(date)
  await page.locator('input[name="distance"]').fill("12300")
  await page
    .getByRole("radio", {
      name: status === "full" ? "Full" : status === "partial" ? "Partial" : "Missed",
    })
    .check()
  if (status !== "missed") {
    await page.locator('input[name="volume"]').fill(status === "partial" ? "20" : "40")
    await page.locator('input[name="unit_price"]').fill("1.80")
    await page.locator('input[name="currency"]').fill("USD")
  }
  if (tags !== "") {
    await page.locator('input[name="tags"]').fill(tags)
  }
}

test("fuel history supports chains, duplicate safety, impact, filters, and ownership", async ({
  page,
  baseURL,
}, testInfo) => {
  const errors: string[] = []
  page.on("console", (message) => {
    if (message.type() !== "error") return
    if (message.text().includes("409 (Conflict)") || message.text().includes("400 (Bad Request)"))
      return
    errors.push(message.text())
  })
  const vehicleID = await seed(page)

  await page.goto(`/vehicles/${vehicleID}/fuel-entries`)
  await expect(page.getByRole("heading", { name: "Fuel history" })).toBeVisible()
  await expect(page.getByText("Economy is unavailable")).toBeVisible()

  await openCreate(page, vehicleID)
  await fillEntry(page, "2026-08-20T09:00", "full", "highway, commute")
  await page.getByRole("button", { name: "Save entry" }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vehicleID}/fuel-entries$`))
  await expect(page.locator(".tag-pill", { hasText: "highway" })).toBeVisible()
  await expect(page.locator(".tag-pill", { hasText: "commute" })).toBeVisible()

  await openCreate(page, vehicleID)
  await fillEntry(page, "2026-08-21T09:00", "partial", "vacation")
  await page.getByRole("button", { name: "Save entry" }).click()
  await expect(page.locator(".entry-row").filter({ hasText: "partial" })).toBeVisible()

  await page.locator('select[name="tag"]').selectOption("highway")
  await page.getByRole("button", { name: "Filter" }).click()
  await expect(page.locator('[data-tag-filter="highway"]')).toBeVisible()
  await expect(page.locator(".entry-row")).toHaveCount(1)
  await page.getByRole("link", { name: "Reset" }).click()
  await expect(page.locator('[data-tag-filter=""]')).toBeVisible()

  await openCreate(page, vehicleID)
  await fillEntry(page, "2026-08-22T09:00", "full")
  await page.getByRole("button", { name: "Save entry" }).click()

  await openCreate(page, vehicleID)
  await fillEntry(page, "2026-08-23T09:00", "missed")
  await page.getByRole("button", { name: "Save entry" }).click()
  await expect(page.locator(".entry-row").filter({ hasText: "missed" })).toBeVisible()

  await page.request.get("/__e2e/duplicate")
  await openCreate(page, vehicleID)
  await fillEntry(page, "2026-08-23T09:00", "full")
  const duplicateResponse = page.waitForResponse(
    (response) => response.url().includes("/fuel-entries") && response.status() === 409,
  )
  await page.getByRole("button", { name: "Save entry" }).click()
  await duplicateResponse
  await expect(page.getByText(/Confirm duplicate/)).toBeVisible()
  await page.getByRole("button", { name: "Save entry" }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vehicleID}/fuel-entries$`))

  await page.goto(`/vehicles/${vehicleID}/fuel-entries?status=partial`)
  await expect(page.locator('[data-filter="status=partial&mode="]')).toBeVisible()
  await page.goto(`/vehicles/${vehicleID}/fuel-entries?cursor=bad`)
  await expect(page.getByText("invalid cursor")).toBeVisible()

  const stale = await page.request.post(
    `/vehicles/${vehicleID}/fuel-entries/${"00000000-0000-0000-0000-000000000001"}/edit`,
    {
      headers: { "If-Match": '"1"' },
      form: { csrf_token: "wrong", version: "1" },
    },
  )
  expect(stale.status()).toBe(403)

  await page.goto(`/vehicles/${vehicleID}/fuel-entries`)
  const editHref = await page.locator('.entry-row a[href*="/edit"]').first().getAttribute("href")
  if (!editHref) throw new Error("entry edit link unavailable")
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "csrf_token")
  if (!csrf) throw new Error("CSRF cookie unavailable")
  const staleIfMatch = await page.request.post(editHref, {
    headers: { "If-Match": '"0"' },
    form: {
      csrf_token: csrf.value,
      occurred_at: "2026-08-25T09:00",
      distance: "12400",
      distance_unit: "km",
      volume: "40",
      volume_unit: "l",
      fill_status: "full",
      vehicle_mode: "odometer",
    },
  })
  expect(staleIfMatch.status()).toBe(412)

  const browser = page.context().browser()
  if (!browser) throw new Error("anonymous browser context unavailable")
  const anonymous = await browser.newContext()
  const anonymousResponse = await anonymous.request.get(
    `${baseURL ?? "http://127.0.0.1:4195"}/vehicles/${vehicleID}/fuel-entries`,
    { maxRedirects: 0 },
  )
  expect(anonymousResponse.status()).toBe(303)
  await anonymous.close()

  await page.goto(`/vehicles/${vehicleID}/fuel-entries`)
  await page.getByRole("link", { name: "Delete" }).first().click()
  await expect(page.getByRole("heading", { name: "Delete this fuel entry?" })).toBeVisible()
  await expect(page.getByText(/recalculates the surrounding history/)).toBeVisible()
  await page.getByRole("button", { name: "Delete and recalculate" }).click()
  await expect(page.getByRole("heading", { name: "History recalculated" })).toBeVisible()

  await page.setViewportSize({ width: 375, height: 900 })
  await page.screenshot({ path: testInfo.outputPath("fuel-history-375.png"), fullPage: true })
  await page.setViewportSize({ width: 768, height: 900 })
  await page.screenshot({ path: testInfo.outputPath("fuel-history-768.png"), fullPage: true })
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.screenshot({ path: testInfo.outputPath("fuel-history-1280.png"), fullPage: true })
  await page.keyboard.press("Tab")
  await expect(page.locator(":focus")).toBeVisible()
  const axe = await new AxeBuilder({ page }).analyze()
  expect(
    axe.violations.filter((violation) => ["serious", "critical"].includes(violation.impact ?? "")),
  ).toEqual([])
  expect(errors).toEqual([])
})

test("fuel entry POST remains usable without JavaScript", async ({ browser }) => {
  const context = await browser.newContext({
    javaScriptEnabled: false,
    viewport: { width: 375, height: 900 },
  })
  const page = await context.newPage()
  const vehicleID = await seed(page)
  await page.goto(`/vehicles/${vehicleID}/fuel-entries/new`)
  await fillEntry(page, "2026-08-24T09:00", "full", "nojs-tag")
  await page.getByRole("button", { name: "Save entry" }).click()
  await expect(page).toHaveURL(new RegExp(`/vehicles/${vehicleID}/fuel-entries$`))
  await expect(page.locator(".tag-pill", { hasText: "nojs-tag" })).toBeVisible()
  await context.close()
})
