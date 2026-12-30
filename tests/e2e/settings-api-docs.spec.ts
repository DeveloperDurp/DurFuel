import { createHash } from "node:crypto"
import { expect, test } from "@playwright/test"
import { auditViewports, issueVehicleToken, resetFixture, setSessionCookie } from "./fixtures"

test("protected settings and developer docs use the fixture server", async ({
  page,
  request,
}, testInfo) => {
  await resetFixture(page)
  const unauthenticated = await page.request.get("/settings/tokens", { maxRedirects: 0 })
  expect(unauthenticated.status()).toBe(303)

  const docs = await page.request.get("/docs/api")
  expect(docs.ok()).toBeTruthy()
  expect(docs.headers()["etag"]).toBeUndefined()
  const openapi = await page.request.get("/docs/api/openapi.yaml")
  const digest = openapi.headers()["etag"]?.replaceAll('"', "")
  expect(digest).toMatch(/^[a-f0-9]{64}$/)
  expect(await docs.text()).toContain(digest)
  expect(openapi.headers()["content-type"]).toContain("application/yaml")
  expect(
    createHash("sha256")
      .update(await openapi.body())
      .digest("hex"),
  ).toBe(digest)
  await page.goto("/docs/api")
  await expect(page.locator("body")).toContainText("Idempotency-Key")
  const docsHome = page.getByRole("link", { name: "Fueltracker" })
  const openapiLink = page.getByRole("link", { name: "Download OpenAPI" })
  await docsHome.focus()
  await page.keyboard.press("Tab")
  await expect(openapiLink).toBeFocused()
  expect(await openapiLink.evaluate((element) => getComputedStyle(element).outlineStyle)).not.toBe(
    "none",
  )
  const openapiDownload = page.waitForEvent("download")
  await page.keyboard.press("Enter")
  expect((await openapiDownload).suggestedFilename()).toBe("openapi.yaml")

  await setSessionCookie(page)
  await page.goto("/settings/tokens")
  await expect(page.getByRole("heading", { name: "Personal access tokens" })).toBeVisible()
  const sessionsLink = page.getByRole("link", { name: "Sessions" })
  const tokensLink = page.getByRole("link", { name: "Tokens" })
  const apiDocsLink = page.getByRole("link", { name: "API docs" })
  await sessionsLink.focus()
  await page.keyboard.press("Tab")
  await expect(tokensLink).toBeFocused()
  await page.keyboard.press("Tab")
  await expect(apiDocsLink).toBeFocused()
  await page.getByLabel("Name").fill("Playwright token")
  const readScope = page.getByLabel("vehicles:read")
  await readScope.focus()
  await expect(readScope).toBeFocused()
  await page.keyboard.press("Space")
  const createButton = page.getByRole("button", { name: "Create token" })
  await createButton.focus()
  await expect(createButton).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(page.getByLabel("Personal access token")).toBeVisible()
  expect((await page.request.get("/settings/tokens")).headers()["cache-control"]).toContain(
    "no-store",
  )
  const token = await page.getByLabel("Personal access token").inputValue()
  const headers = { Authorization: `Bearer ${token}` }
  expect((await request.get("/api/v1/vehicles", { headers })).status()).toBe(200)
  await page.goto("/settings/tokens")
  await expect(page.getByLabel("Personal access token")).toHaveCount(0)
  expect(await page.content()).not.toContain("ft_pat_")
  const tokenRevoke = page.getByRole("button", { name: "Revoke" }).first()
  await tokenRevoke.focus()
  await expect(tokenRevoke).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/tokens$/)
  await expect(page.locator("#flash")).toContainText("Token revoked.")
  await expect(page.getByText("Playwright token", { exact: true })).toBeVisible()
  expect((await request.get("/api/v1/vehicles", { headers })).status()).toBe(401)
  await page.goto("/settings/sessions")
  await expect(page.getByRole("heading", { name: "Sessions" })).toBeVisible()
  const sessionRevoke = page.getByRole("button", { name: "Revoke" }).first()
  await sessionRevoke.focus()
  await expect(sessionRevoke).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/sessions$/)
  await expect(page.locator("#flash")).toContainText("Session revoked.")

  await expect(page.getByText("Revoked", { exact: true })).toBeVisible()
  await expect(sessionRevoke).toHaveCount(0)
  await auditViewports(page, testInfo, "sessions")
})

test("reset invalidates issued tokens and clears the token list", async ({ page, request }) => {
  await resetFixture(page)
  await setSessionCookie(page)
  const token = await issueVehicleToken(page, "Reset test")
  const headers = { Authorization: `Bearer ${token}` }
  expect((await request.get("/api/v1/vehicles", { headers })).status()).toBe(200)
  await resetFixture(page)
  expect((await request.get("/api/v1/vehicles", { headers })).status()).toBe(401)
  await page.goto("/settings/tokens")
  await expect(page.getByRole("heading", { name: "Personal access tokens" })).toBeVisible()
  await expect(page.getByText("Reset test", { exact: true })).toHaveCount(0)
})

test("copy handles denial and restarts the feedback timer on repeated clicks", async ({ page }) => {
  const errors: string[] = []
  page.on("pageerror", (error) => errors.push(error.message))
  await page.clock.install({ time: new Date("2026-08-01T00:00:00Z") })
  await page.goto("/docs/api")
  await page.evaluate(() => {
    let denied = true
    navigator.clipboard.writeText = async () => {
      if (denied) {
        denied = false
        throw new DOMException("Denied", "NotAllowedError")
      }
    }
  })
  const button = page.locator('[data-copy-source="api-curl-example"] button')
  await page.clock.pauseAt(new Date("2026-08-01T00:01:00Z"))
  await button.click()
  await expect(button).toHaveText("Copy example")
  await button.click()
  await expect(button).toHaveText("Copied")
  await page.clock.fastForward(1500)
  await button.click()
  await page.clock.fastForward(1500)
  expect.soft(errors).toEqual([])
  await expect(button).toHaveText("Copied", { timeout: 500 })
  await page.clock.fastForward(1100)
  await expect(button).toHaveText("Copy example")
})
