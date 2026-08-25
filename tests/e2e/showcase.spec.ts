import { mkdirSync, readFileSync } from "node:fs"
import { AxeBuilder } from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

const evidenceDir =
  process.env["TASK11_EVIDENCE_DIR"] ?? ".omo/evidence/start-work/task-11-final-confirm2"
mkdirSync(evidenceDir, { recursive: true })

test("built showcase passes runtime, responsive, accessibility, and progressive enhancement checks", async ({
  browser,
  page,
}) => {
  const external: string[] = []
  const errors: string[] = []
  page.on("request", (request) => {
    if (!request.url().startsWith("http://127.0.0.1:4173")) external.push(request.url())
  })
  page.on("console", (message) => {
    if (message.type() === "error") errors.push(message.text())
  })
  page.on("pageerror", (error) => errors.push(String(error)))
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (event) => {
      document.documentElement.setAttribute("data-csp-violation", event.violatedDirective)
    })
  })
  await page.goto("/", { waitUntil: "networkidle" })

  const runtime = await page.evaluate(() => {
    const canvas = document.querySelector<HTMLCanvasElement>("canvas[data-chart]")
    const bounds = canvas?.getBoundingClientRect()
    return {
      alpine: document.documentElement.getAttribute("data-fueltracker-ready"),
      htmx: document.documentElement.getAttribute("data-htmx-ready"),
      chart: canvas?.getAttribute("data-chart-ready"),
      visible:
        canvas !== null &&
        getComputedStyle(canvas).display !== "none" &&
        (bounds?.width ?? 0) > 0 &&
        (bounds?.height ?? 0) > 0,
      csp: document.documentElement.getAttribute("data-csp-violation"),
    }
  })
  expect(runtime).toEqual({ alpine: "true", htmx: "true", chart: "true", visible: true, csp: null })
  expect(external).toEqual([])
  expect(errors).toEqual([])

  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(page.locator("canvas[data-chart]")).toBeVisible()
    await expect(page.locator("main")).toBeVisible()
    await page.screenshot({ path: `${evidenceDir}/showcase-${width}.png`, fullPage: true })
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(overflow).toBeLessThanOrEqual(1)
  }

  const axe = await new AxeBuilder({ page }).analyze()
  expect(
    axe.violations.filter((violation) => ["serious", "critical"].includes(violation.impact ?? "")),
  ).toEqual([])
  await page.keyboard.press("Tab")
  await expect(page.locator(".skip-link")).toBeFocused()
  await page.focus("[data-dialog-open]")
  await page.keyboard.press("Enter")
  await expect(page.locator("#delete-dialog")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.locator("[data-dialog-open]")).toBeFocused()
  await page.focus("#tab-overview")
  await page.keyboard.press("ArrowRight")
  await expect(page.locator("#tab-history")).toBeFocused()

  const reduced = await browser.newContext({
    reducedMotion: "reduce",
    viewport: { width: 375, height: 900 },
  })
  const reducedPage = await reduced.newPage()
  await reducedPage.goto("http://127.0.0.1:4173/", { waitUntil: "networkidle" })
  expect(
    await reducedPage.evaluate(() => getComputedStyle(document.documentElement).scrollBehavior),
  ).toBe("auto")
  await reduced.close()

  const forced = await browser.newContext({
    forcedColors: "active",
    viewport: { width: 1280, height: 900 },
  })
  const forcedPage = await forced.newPage()
  await forcedPage.goto("http://127.0.0.1:4173/", { waitUntil: "networkidle" })
  expect(await forcedPage.locator("canvas[data-chart]").isVisible()).toBe(true)
  await forced.close()

  const noScript = await browser.newContext({
    javaScriptEnabled: false,
    viewport: { width: 375, height: 900 },
  })
  const noScriptPage = await noScript.newPage()
  await noScriptPage.goto("http://127.0.0.1:4173/", { waitUntil: "networkidle" })
  expect(await noScriptPage.locator("main").count()).toBe(1)
  expect(await noScriptPage.locator("nav").count()).toBeGreaterThan(0)
  await noScript.close()
})

test("built manifest references real immutable assets", async () => {
  const manifest = readFileSync("web/dist/manifest.json", "utf8")
  expect(manifest).toContain("app-")
  expect(manifest).toContain("styles-")
})
