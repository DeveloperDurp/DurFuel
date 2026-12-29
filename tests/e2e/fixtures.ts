import { AxeBuilder } from "@axe-core/playwright"
import type { Page, TestInfo } from "@playwright/test"
import { test as base, expect } from "@playwright/test"

export const test = base.extend<{
  audit: (name: string) => Promise<void>
  quality: undefined
}>({
  quality: [
    async ({ page, baseURL }, use) => {
      const errors = collectPageErrors(page)
      const external: string[] = []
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
  audit: async ({ page }, use, testInfo) => {
    await use(async (name) => {
      await page.screenshot({ path: testInfo.outputPath(`${name}-audit.png`), fullPage: false })
      await expectNoOverflow(page)
    })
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

export async function issueVehicleToken(page: Page, name: string) {
  await page.goto("/settings/tokens")
  await page.getByLabel("Name").fill(name)
  await page.getByLabel("vehicles:read").check()
  await page.getByRole("button", { name: "Create token" }).click()
  return page.getByLabel("Personal access token").inputValue()
}

export async function seedFuel(page: Page): Promise<string> {
  const response = await page.request.get("/__e2e/seed-fuel")
  expect(response.ok()).toBeTruthy()
  const body = (await response.json()) as { vehicleID: string }
  await setSessionCookie(page)
  return body.vehicleID
}

export async function setSessionCookie(page: Page, value = "e2e-session") {
  const url = process.env["E2E_BASE_URL"] ?? "http://127.0.0.1"
  await page.context().addCookies([{ name: "session", value, url }])
}

export async function seedDashboard(page: Page) {
  const response = await page.request.get("/__e2e/seed-dashboard")
  expect(response.ok()).toBeTruthy()
  await setSessionCookie(page)
  return (await response.json()) as { commuterID: string; vanID: string; spareID: string }
}

export function collectPageErrors(page: Page) {
  const errors: string[] = []
  page.on("console", (message) => {
    if (message.type() === "error") errors.push(message.text())
  })
  page.on("pageerror", (error) => errors.push(error.message))
  return errors
}

export async function expectNoOverflow(page: Page, tolerance = 1) {
  const overflow = await page.evaluate(
    () =>
      document.documentElement.scrollWidth -
      Math.min(window.innerWidth, document.documentElement.clientWidth),
  )
  expect(overflow).toBeLessThanOrEqual(tolerance)
}

export async function expectNoSeriousA11yViolations(page: Page) {
  const report = await new AxeBuilder({ page }).analyze()
  expect(
    report.violations.filter((item) => ["critical", "serious"].includes(item.impact ?? "")),
  ).toEqual([])
}

export async function installCspMonitor(page: Page) {
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (event) => {
      document.documentElement.setAttribute("data-csp-violation", event.violatedDirective)
    })
  })
}

export async function readThemeState(page: Page) {
  return page.evaluate(() => {
    const root = document.documentElement
    const styles = getComputedStyle(root)
    return {
      attr: root.getAttribute("data-theme"),
      stored: window.localStorage.getItem("fueltracker-theme"),
      canvas: styles.getPropertyValue("--canvas").trim(),
      chart1: styles.getPropertyValue("--chart-1").trim(),
      csp: root.getAttribute("data-csp-violation"),
    }
  })
}

export async function auditViewports(page: Page, testInfo: TestInfo, name: string) {
  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    await expectNoOverflow(page)
    await expectNoSeriousA11yViolations(page)
    await page.screenshot({ path: testInfo.outputPath(`${name}-${width}.png`), fullPage: true })
  }
}
