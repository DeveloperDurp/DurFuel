import { mkdirSync } from "node:fs"

import type { Page } from "@playwright/test"
import { test as base, expect } from "@playwright/test"

export const test = base.extend<{
  audit: (page: Page, name: string) => Promise<void>
  quality: undefined
}>({
  quality: [
    async ({ page, baseURL }, use) => {
      const errors: string[] = []
      const external: string[] = []
      page.on("console", (message) => {
        if (message.type() === "error") errors.push(message.text())
      })
      page.on("pageerror", (error) => errors.push(error.message))
      page.on("request", (request) => {
        if (!request.url().startsWith(baseURL ?? "")) external.push(request.url())
      })
      await use(undefined)
      expect(errors).toEqual([])
      expect(external).toEqual([])
      expect(
        await page.evaluate(() => {
          const active = document.activeElement
          return active === null || active === document.body || active.getClientRects().length > 0
        }),
      ).toBe(true)
    },
    { auto: true },
  ],
  audit: async ({ page: _page }, use) => {
    const evidenceDir = process.env["TASK25_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-25-fix"
    mkdirSync(evidenceDir, { recursive: true })
    await use(async (page, name) => audit(page, name, evidenceDir))
  },
})

export { expect }

export async function resetFixture(page: Page): Promise<void> {
  const response = await page.request.post("/__mailpit/reset")
  expect(response.status()).toBe(204)
}

export async function signIn(page: Page, password = "new correct horse"): Promise<void> {
  await page.goto("/login")
  await page.getByLabel("Email address").fill("driver@example.test")
  await page.getByLabel("Password").fill(password)
  await page.getByRole("button", { name: "Sign in" }).click()
  await expect(page).toHaveURL(/\/dashboard$/)
}

export async function seedFuel(page: Page): Promise<string> {
  const response = await page.request.get("/__e2e/seed-fuel")
  expect(response.ok()).toBeTruthy()
  const body = (await response.json()) as { vehicleID: string }
  await page
    .context()
    .addCookies([{ name: "session", value: "e2e-session", domain: "127.0.0.1", path: "/" }])
  return body.vehicleID
}

async function audit(page: Page, name: string, evidenceDir: string): Promise<void> {
  expect(name).toMatch(/^[a-z-]+$/)
  await page.screenshot({ path: `${evidenceDir}/${name}-audit.png`, fullPage: false })
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1),
  ).toBe(true)
}
