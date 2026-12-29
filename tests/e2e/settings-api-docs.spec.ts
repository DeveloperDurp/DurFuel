import { createHash } from "node:crypto"

import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

test("protected settings and developer docs use the fixture server", async ({
  page,
  request,
  context,
}, testInfo) => {
  const unauthenticated = await request.get("/settings/tokens", { maxRedirects: 0 })
  expect(unauthenticated.status()).toBe(303)

  const docs = await request.get("/docs/api")
  expect(docs.ok()).toBeTruthy()
  expect(docs.headers()["etag"]).toBeUndefined()
  const openapi = await request.get("/docs/api/openapi.yaml")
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

  await context.addCookies([
    { name: "session", value: "e2e-session", domain: "127.0.0.1", path: "/" },
  ])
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
  await page.reload()
  await page.goto("/settings/tokens")
  const secretField = page.getByLabel("Personal access token")
  if ((await secretField.count()) > 0) await expect(secretField).toHaveValue("")
  expect(await page.content()).not.toContain("ft_pat_")
  const tokenRevoke = page.getByRole("button", { name: "Revoke" }).first()
  await tokenRevoke.focus()
  await expect(tokenRevoke).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/tokens$/)

  await page.goto("/settings/sessions")
  await expect(page.getByRole("heading", { name: "Sessions" })).toBeVisible()
  const sessionRevoke = page.getByRole("button", { name: "Revoke" }).first()
  await sessionRevoke.focus()
  await expect(sessionRevoke).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(page).toHaveURL(/\/sessions$/)

  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    expect(
      (await new AxeBuilder({ page }).analyze()).violations.filter((item) =>
        ["critical", "serious"].includes(item.impact ?? ""),
      ),
    ).toEqual([])
    await page.screenshot({ path: testInfo.outputPath(`sessions-${width}.png`), fullPage: true })
  }
})
