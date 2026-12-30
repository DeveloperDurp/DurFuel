import { readFile } from "node:fs/promises"
import { expect, type Page, test } from "@playwright/test"
import { auditViewports, resetFixture, seedFuel, setSessionCookie, signIn } from "./fixtures"

const vehicleID = "00000000-0000-0000-0000-000000000020"
const header =
  "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes"
const first = `1,${vehicleID},E2E vehicle,2026-08-20T12:00:00Z,2026-08-20,0,odometer,,,12000,km,40,l,,1.50,USD,full,,,,,first record`
const second = `1,${vehicleID},E2E vehicle,2026-08-21T12:00:00Z,2026-08-21,0,odometer,,,12300,km,30,l,,1.55,USD,full,,,,,second record`
const validCSV = [header, first, second].join("\n")

async function openImport(page: Page, content: string, filename = "records.csv") {
  await page.goto(`/vehicles/${vehicleID}/data`)
  await page
    .locator("#csv-file")
    .setInputFiles({ name: filename, mimeType: "text/csv", buffer: Buffer.from(content) })
  await page.getByRole("button", { name: "Preview import" }).click()
}

test.describe("CSV portability", () => {
  test.beforeEach(async ({ page }) => resetFixture(page))

  test("valid preview confirms once, exports, reparses, and passes axe", async ({
    page,
  }, testInfo) => {
    await signIn(page)
    await seedFuel(page)
    await openImport(page, validCSV)
    await expect(page.getByText("Review batch", { exact: true })).toBeVisible()
    await expect(page.getByText("No entries have been committed")).toBeVisible()
    await expect(page.getByText("Schema mapping:")).toBeVisible()
    await page.screenshot({ path: testInfo.outputPath("valid-preview.png"), fullPage: true })
    const confirm = page.getByRole("button", { name: "Confirm import" })
    await confirm.focus()
    await expect(confirm).toBeFocused()
    await confirm.press("Enter")
    await expect(page.getByText("Imported 2 fuel entries.")).toBeVisible()
    await expect(page.getByRole("button", { name: "Confirm import" })).toHaveCount(0)

    const response = await page.request.get(
      `/vehicles/${vehicleID}/export?from=2026-01-01&until=2026-08-23`,
    )
    expect(response.ok()).toBeTruthy()
    expect(response.headers()["content-disposition"]).toContain("attachment")
    const exported = await response.text()
    expect(exported.split("\n", 1)[0]).toContain("schema_version")
    expect(exported).toContain(vehicleID)
    expect(exported).toContain("first record")
    expect(exported).toContain("second record")
    await auditViewports(page, testInfo, "valid")
    await openImport(page, exported, "roundtrip.csv")
    await expect(page.getByText("2 rows", { exact: true })).toBeVisible()
    await expect(page.getByRole("button", { name: "Confirm import" })).toBeEnabled()
  })

  test("unswapped HTML errors show a safe fallback and allow retry", async ({ page }) => {
    await signIn(page)
    await seedFuel(page)
    await page.route("**/vehicles/*/data", (route) =>
      route.request().method() === "POST"
        ? route.fulfill({ status: 503, contentType: "text/html", body: "<p>upstream failure</p>" })
        : route.continue(),
    )
    await openImport(page, validCSV)
    await expect(page.getByRole("alert")).toContainText("Request failed")
    await expect(page.getByText("upstream failure")).toHaveCount(0)
    await page.unroute("**/vehicles/*/data")
    await page.getByRole("button", { name: "Preview import" }).click()
    await expect(page.getByText("Review batch", { exact: true })).toBeVisible()
  })

  test("mixed invalid rows show safe errors and block confirmation", async ({ page }) => {
    await signIn(page)
    await seedFuel(page)
    await openImport(page, validCSV.replace("12300,km,30", "12300,km,bad"))
    await expect(page.getByRole("alert")).toContainText("row error")
    await expect(page.getByRole("button", { name: "Confirm import" })).toBeDisabled()
    const errorLink = page.getByRole("link", { name: "Download error report" })
    const download = await Promise.all([page.waitForEvent("download"), errorLink.click()])
    expect(download[0].suggestedFilename()).toBe("fueltracker-import-errors.csv")
    expect(await readFile(await download[0].path(), "utf8")).toContain("3,rejected,")
    const href = await errorLink.getAttribute("href")
    expect(href).toMatch(/errors\.csv$/)
    await setSessionCookie(page, "other-session")
    const foreign = await page.request.get(href ?? "")
    expect(foreign.status()).toBe(404)
    expect(foreign.headers()["content-disposition"]).toBeUndefined()
    await page.context().clearCookies({ name: "session" })
    const anonymous = await page.request.get(href ?? "", { maxRedirects: 0 })
    expect(anonymous.status()).toBe(303)
    expect(anonymous.headers()["location"]).toBe("/login")
  })

  test("duplicate advisory, oversized upload, cancel, expiry, stale, foreign, and CSRF are actionable", async ({
    page,
  }) => {
    await signIn(page)
    await seedFuel(page)
    await openImport(page, [header, first, first].join("\n"))
    await expect(page.getByRole("status")).toContainText("Duplicate advisory")
    await page.getByRole("button", { name: "Cancel" }).click()
    await expect(page).toHaveURL(/\/dashboard$/)

    await page.goto(`/vehicles/${vehicleID}/data`)
    await page.locator("#csv-file").setInputFiles({
      name: "oversized.csv",
      mimeType: "text/csv",
      buffer: Buffer.alloc(10 * 1024 * 1024 + 1, 65),
    })
    await page.getByRole("button", { name: "Preview import" }).click()
    await expect(page.getByRole("alert")).toContainText("larger than 10 MiB")

    await openImport(page, validCSV)
    const expiredConfirm = page.getByRole("button", { name: "Confirm import" })
    await expect(expiredConfirm).toBeEnabled()
    expect((await page.request.post("/__e2e/expire-imports")).status()).toBe(204)
    await expiredConfirm.click()
    await expect(page.getByRole("alert")).toContainText("expired")

    await openImport(page, validCSV)
    const staleURL = await page.locator("form[action*='/confirm']").getAttribute("action")
    expect(staleURL).toBeTruthy()
    const csrf = (await page.context().cookies()).find(
      (cookie) => cookie.name === "csrf_token",
    )?.value
    expect(csrf).toBeTruthy()
    const stale = await page.request.post(staleURL ?? "", {
      form: { csrf_token: csrf ?? "", version: "999" },
    })
    expect(stale.status()).toBe(409)
    const rejectedCSRF = await page.request.post(staleURL ?? "", { form: { version: "1" } })
    expect(rejectedCSRF.status()).toBe(403)
    const missing = await page.request.post(
      `/imports/00000000-0000-0000-0000-000000000404/confirm`,
      { form: { csrf_token: csrf ?? "", version: "1" } },
    )
    expect(missing.status()).toBe(409)
    const form = { csrf_token: csrf ?? "", version: "1" }
    await page.context().clearCookies({ name: "session" })
    const anonymous = await page.request.post(staleURL ?? "", { form, maxRedirects: 0 })
    expect(anonymous.status()).toBe(303)
    expect(anonymous.headers()["location"]).toBe("/login")
    await setSessionCookie(page, "other-session")
    const foreign = await page.request.post(staleURL ?? "", { form })
    expect(foreign.status()).toBe(409)
    await setSessionCookie(page)
    expect((await page.request.post(staleURL ?? "", { form })).status()).toBe(200)
    expect((await page.request.post(staleURL ?? "", { form })).status()).toBe(409)
  })

  test("no-JavaScript upload and download fallback work without external requests", async ({
    browser,
    baseURL,
  }) => {
    const page = await browser.newPage({ javaScriptEnabled: false })
    const external: string[] = []
    page.on("request", (request) => {
      if (!request.url().startsWith(baseURL ?? "")) external.push(request.url())
    })
    await signIn(page)
    await seedFuel(page)
    await openImport(page, validCSV)
    await expect(page.getByText("Review batch", { exact: true })).toBeVisible()
    await page.getByRole("button", { name: "Confirm import" }).click()
    await expect(page.getByText("Imported 2 fuel entries.")).toBeVisible()
    const scriptSources = await page
      .locator("script[src]")
      .evaluateAll((elements) => elements.map((element) => element.getAttribute("src") ?? ""))
    for (const src of scriptSources) expect(src.startsWith("/")).toBe(true)
    await page.goto(`/vehicles/${vehicleID}/data`)
    const download = page.waitForEvent("download")
    await page.getByRole("button", { name: "Download export" }).click()
    const saved = await download
    expect(saved.suggestedFilename()).toContain(vehicleID)
    expect(await readFile(await saved.path(), "utf8")).toContain("second record")
    expect(external).toEqual([])
    await page.close()
  })
})
