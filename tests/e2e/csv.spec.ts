import AxeBuilder from "@axe-core/playwright"
import { expect, type Page, test } from "@playwright/test"

const evidenceDir = process.env["TASK22_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-22-fix"
const vehicleID = "00000000-0000-0000-0000-000000000020"
const validCSV = "schema_version,vehicle_id\n1,vehicle\n"

async function signIn(page: Page) {
  await page.goto("/login")
  await page.getByLabel("Email address").fill("driver@example.test")
  await page.getByLabel("Password").fill("new correct horse")
  await page.getByRole("button", { name: "Sign in" }).click()
  await expect(page).toHaveURL(/\/dashboard$/)
  const seed = await page.request.post("/__e2e/seed-fuel")
  expect(seed.ok()).toBeTruthy()
}

async function openImport(page: Page, content: string, filename = "records.csv") {
  await page.goto(`/vehicles/${vehicleID}/data`)
  await page
    .locator("#csv-file")
    .setInputFiles({ name: filename, mimeType: "text/csv", buffer: Buffer.from(content) })
  await page.getByRole("button", { name: "Preview import" }).click()
}

test.describe("CSV portability", () => {
  test.beforeEach(async ({ request }) => {
    const reset = await request.post("/__mailpit/reset")
    expect(reset.ok()).toBeTruthy()
  })

  test("valid preview confirms once, exports, reparses, and passes axe", async ({ page }) => {
    await signIn(page)
    await openImport(page, validCSV)
    await expect(page.getByText("Review batch", { exact: true })).toBeVisible()
    await expect(page.getByText("No entries have been committed")).toBeVisible()
    await expect(page.getByText("Schema mapping:")).toBeVisible()
    await page.screenshot({ path: `${evidenceDir}/valid-preview.png`, fullPage: true })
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
    await expect(page.locator("body")).toHaveCSS("overflow-x", "visible")
    for (const width of [375, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 })
      const report = await new AxeBuilder({ page }).analyze()
      expect(
        report.violations.filter((violation) =>
          ["critical", "serious"].includes(violation.impact ?? ""),
        ),
      ).toEqual([])
      await page.screenshot({ path: `${evidenceDir}/valid-${width}.png`, fullPage: true })
    }
  })

  test("mixed invalid rows show safe errors and block confirmation", async ({ page }) => {
    await signIn(page)
    await openImport(page, "invalid row")
    await expect(page.getByRole("alert")).toContainText("row error")
    await expect(page.getByRole("button", { name: "Confirm import" })).toBeDisabled()
    const errorLink = page.getByRole("link", { name: "Download error report" })
    const download = await Promise.all([page.waitForEvent("download"), errorLink.click()])
    expect(download[0].suggestedFilename()).toBe("fueltracker-import-errors.csv")
    expect(await download[0].createReadStream()).toBeTruthy()
  })

  test("duplicate advisory, oversized upload, cancel, expiry, stale, foreign, and CSRF are actionable", async ({
    page,
  }) => {
    await signIn(page)
    await openImport(page, "duplicate row")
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

    await openImport(page, "expired row")
    const expiredConfirm = page.getByRole("button", { name: "Confirm import" })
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
    const foreign = await page.request.post(
      `/imports/00000000-0000-0000-0000-000000000404/confirm`,
      { form: { csrf_token: csrf ?? "", version: "1" } },
    )
    expect(foreign.status()).toBe(409)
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
    await openImport(page, validCSV)
    await expect(page.getByText("Review batch", { exact: true })).toBeVisible()
    await page.getByRole("button", { name: "Confirm import" }).click()
    await expect(page.getByText("Imported 2 fuel entries.")).toBeVisible()
    expect(external).toEqual([])
    const scriptSources = await page
      .locator("script[src]")
      .evaluateAll((elements) => elements.map((element) => element.getAttribute("src") ?? ""))
    for (const src of scriptSources) expect(src.startsWith("/")).toBe(true)
    await page.close()
  })
})
