import { expect, test } from "@playwright/test"
import {
  auditViewports,
  collectPageErrors,
  expectNoSeriousA11yViolations,
  resetFixture,
  seedFuel,
  setSessionCookie,
  signIn,
} from "./fixtures"

test.describe("account and vehicle web surface", () => {
  test.beforeEach(async ({ page }) => resetFixture(page))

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

    await page.getByLabel("Email address").fill("driver@example.test")
    await page.getByLabel("Password").fill("correct horse battery")
    await page.getByRole("button", { name: "Sign in" }).click()
    await expect(page.getByText("Email or password is incorrect.")).toBeVisible()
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

  test("vehicle lifecycle exposes year and confirms a tracking epoch change", async ({
    page,
  }, testInfo) => {
    await signIn(page)
    await expectNoSeriousA11yViolations(page)
    await page.screenshot({ path: testInfo.outputPath("dashboard-empty-1280.png"), fullPage: true })
    await page.getByRole("link", { name: "Add vehicle" }).first().click()
    await page.getByLabel("Nickname").fill("通勤用の車")
    await page.getByLabel("Year").fill("2020")
    await page.getByLabel("Make").fill("Example")
    await page.getByLabel("Model").fill("Long model name for wrapping")
    await page.route("**/vehicles", (route) =>
      route.fulfill({ status: 503, contentType: "text/html", body: "<p>upstream failure</p>" }),
    )
    await page.getByRole("button", { name: "Save vehicle" }).click()
    await expect(page.getByRole("alert")).toContainText("Request failed")
    await expect(page.getByText("upstream failure")).toHaveCount(0)
    await expect(page.getByLabel("Nickname")).toHaveValue("通勤用の車")
    await page.screenshot({ path: testInfo.outputPath("vehicle-error.png"), fullPage: true })
    await page.unroute("**/vehicles")
    await page.getByRole("button", { name: "Save vehicle" }).click()
    await expect(page).toHaveURL(/\/vehicles$/)
    await expect(page.getByText("通勤用の車")).toBeVisible()
    await expect(page.getByText(/2020/)).toBeVisible()
    await auditViewports(page, testInfo, "vehicles")
    await page.goto("/dashboard")
    await auditViewports(page, testInfo, "dashboard")
    await page.goto("/vehicles")

    await page.getByRole("link", { name: "Edit" }).click()
    await expect(page.getByLabel("Year")).toHaveValue("2020")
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

  test("CSRF, HX, no-JS, ownership, responsive, and axe checks", async ({
    page,
    context,
  }, testInfo) => {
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

    await auditViewports(page, testInfo, "login")

    await signIn(page)
    const id = await seedFuel(page)
    await setSessionCookie(page, "other-session")
    const foreign = await page.goto(`/vehicles/${id}/edit`)
    expect(foreign?.status()).toBe(404)
  })

  test("core login form submits without JavaScript", async ({ browser }) => {
    const noJS = await browser.newPage({ javaScriptEnabled: false })
    await signIn(noJS)
    await noJS.close()
  })

  test("referenced account routes have zero browser console errors", async ({ page }) => {
    const errors = collectPageErrors(page)
    for (const route of ["/signup", "/login", "/forgot", "/reset?token=missing"]) {
      await page.goto(route)
    }
    await signIn(page)
    await page.goto("/vehicles")
    await expect(page).toHaveURL(/\/vehicles$/)
    await expect(page.getByRole("heading", { name: "Vehicles", exact: true })).toBeVisible()
    expect(errors).toEqual([])
  })
})
