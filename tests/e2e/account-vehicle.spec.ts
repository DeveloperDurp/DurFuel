import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

const evidenceDir = process.env["TASK19_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-19-fix"

test.describe("account and vehicle web surface", () => {
  test.beforeEach(async ({ request }) => {
    const reset = await request.post("/__mailpit/reset")
    expect(reset.ok()).toBeTruthy()
  })

  test("signup, deterministic mail verification, login, reset, and logout", async ({
    page,
    request,
  }) => {
    await page.goto("/signup")
    await expect(page.getByRole("heading", { name: "Create your account" })).toBeVisible()
    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("correct horse battery")
    await page.getByRole("button", { name: "Create account" }).click()
    await expect(page).toHaveURL(/\/login$/)

    const mail = await request.get("/__mailpit/messages")
    expect(mail.ok()).toBeTruthy()
    expect(await mail.json()).toEqual(
      expect.objectContaining({ verificationToken: "verify-driver" }),
    )

    await page.goto("/verify?token=verify-driver")
    await expect(page.locator("#flash")).toContainText("Your email is verified")
    await page.getByRole("link", { name: "Continue to sign in" }).click()
    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("correct horse battery")
    await page.getByRole("button", { name: "Sign in" }).click()
    await expect(page).toHaveURL(/\/dashboard$/)

    await page.goto("/forgot")
    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByRole("button", { name: "Send reset link" }).click()
    await expect(page).toHaveURL(/\/forgot$/)
    await page.goto("/reset?token=reset-driver")
    await page.getByLabel("New password").fill("new correct horse")
    await page.getByRole("button", { name: "Update password" }).click()
    await expect(page).toHaveURL(/\/login$/)

    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("new correct horse")
    await page.getByRole("button", { name: "Sign in" }).click()
    await page.getByRole("button", { name: "Sign out" }).click()
    await expect(page).toHaveURL(/\/login$/)
  })

  test("vehicle lifecycle exposes year and confirms a tracking epoch change", async ({ page }) => {
    await page.goto("/login")
    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("new correct horse")
    await page.getByRole("button", { name: "Sign in" }).click()
    await expect(page).toHaveURL(/\/dashboard$/)
    expect(
      (await new AxeBuilder({ page }).analyze()).violations.filter((violation) =>
        ["critical", "serious"].includes(violation.impact ?? ""),
      ),
    ).toEqual([])
    await page.screenshot({ path: `${evidenceDir}/dashboard-1280.png`, fullPage: true })
    await page.getByRole("link", { name: "Add vehicle" }).first().click()
    await page.getByLabel("Nickname").fill("通勤用の車")
    await page.getByLabel("Year").fill("2020")
    await page.getByLabel("Make").fill("Example")
    await page.getByLabel("Model").fill("Long model name for wrapping")
    await page.getByRole("button", { name: "Save vehicle" }).click()
    await expect(page).toHaveURL(/\/vehicles$/)
    await expect(page.getByText("通勤用の車")).toBeVisible()
    for (const width of [375, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 })
      expect(
        (await new AxeBuilder({ page }).analyze()).violations.filter((violation) =>
          ["critical", "serious"].includes(violation.impact ?? ""),
        ),
      ).toEqual([])
      await page.screenshot({ path: `${evidenceDir}/vehicles-${width}.png`, fullPage: true })
    }
    await page.goto("/dashboard")
    for (const width of [375, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 })
      expect(
        (await new AxeBuilder({ page }).analyze()).violations.filter((violation) =>
          ["critical", "serious"].includes(violation.impact ?? ""),
        ),
      ).toEqual([])
      await page.screenshot({ path: `${evidenceDir}/dashboard-${width}.png`, fullPage: true })
    }
    await page.goto("/vehicles")

    await page.getByRole("link", { name: "Edit" }).click()
    await page.getByLabel("Tracking mode").selectOption("trip")
    await page.getByRole("button", { name: "Save vehicle" }).click()
    await expect(page.getByRole("dialog", { name: "Start a new tracking period?" })).toBeVisible()
    await expect(page.getByText("new calculation epoch")).toBeVisible()
    await page.getByRole("button", { name: "Confirm mode change" }).click()
    await expect(page).toHaveURL(/\/vehicles$/)

    await page.getByRole("button", { name: "Retire" }).click()
    await expect(page.getByText("Retired", { exact: true })).toBeVisible()
    await page.getByRole("button", { name: "Reactivate" }).click()
    await expect(page.getByText("Active", { exact: true })).toBeVisible()
  })

  test("CSRF, HX, no-JS, ownership, responsive, and axe checks", async ({ page, context }) => {
    await page.goto("/login")
    const referencedAssets = await page
      .locator('script[src], link[rel="stylesheet"]')
      .evaluateAll((elements) =>
        elements.map((element) =>
          element instanceof HTMLScriptElement ? element.src : (element as HTMLLinkElement).href,
        ),
      )
    for (const asset of referencedAssets) {
      const response = await page.request.get(asset)
      expect(response.ok()).toBeTruthy()
      const contentType = response.headers()["content-type"] ?? ""
      const body = await response.body()
      expect(body.byteLength).toBeGreaterThan(0)
      expect(new TextDecoder().decode(body.subarray(0, 1))).not.toBe("<")
      if (asset.endsWith(".js")) expect(contentType).toContain("javascript")
      if (asset.endsWith(".css")) expect(contentType).toContain("text/css")
    }
    const favicon = await page.request.get("/favicon.ico")
    expect(favicon.status()).toBe(204)
    const csrf = await context.cookies()
    const token = csrf.find((cookie) => cookie.name === "csrf_token")?.value
    expect(token).toBeTruthy()
    const rejected = await page.request.post("/login", {
      form: { csrf_token: "wrong" },
      headers: { "HX-Request": "true" },
    })
    expect(rejected.status()).toBe(403)
    expect(await rejected.text()).toContain("Request could not be completed")

    for (const width of [375, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 })
      const report = await new AxeBuilder({ page }).analyze()
      expect(
        report.violations.filter((violation) =>
          ["critical", "serious"].includes(violation.impact ?? ""),
        ),
      ).toEqual([])
      await expect(page.locator("body")).toHaveCSS("overflow-x", "visible")
      await page.screenshot({ path: `${evidenceDir}/login-${width}.png`, fullPage: true })
    }

    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("new correct horse")
    await page.getByRole("button", { name: "Sign in" }).click()
    const foreign = await page.goto("/vehicles/00000000-0000-0000-0000-000000000404/edit")
    expect(foreign?.status()).toBe(404)
  })

  test("core login form submits without JavaScript", async ({ browser, baseURL }) => {
    const noJS = await browser.newPage({ javaScriptEnabled: false })
    await noJS.goto(`${baseURL ?? "http://127.0.0.1:4173"}/login`)
    await noJS.getByLabel("Email address").fill("driver@example.test")
    await noJS.getByLabel("Password").fill("new correct horse")
    await noJS.getByRole("button", { name: "Sign in" }).click()
    await expect(noJS).toHaveURL(/\/dashboard$/)
    await noJS.close()
  })

  test("referenced account routes have zero browser console errors", async ({ page }) => {
    const errors: string[] = []
    page.on("console", (message) => {
      if (message.type() === "error") errors.push(message.text())
    })
    page.on("pageerror", (error) => errors.push(error.message))
    for (const route of ["/signup", "/login", "/forgot", "/reset?token=missing", "/vehicles"]) {
      await page.goto(route)
    }
    expect(errors).toEqual([])
  })
})
