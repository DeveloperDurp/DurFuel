import { createHash } from "node:crypto"
import { readFileSync } from "node:fs"
import { expect, test } from "@playwright/test"
import {
  collectPageErrors,
  expectNoOverflow,
  expectNoSeriousA11yViolations,
  installCspMonitor,
  readThemeState,
} from "./fixtures"

test("built showcase passes runtime, responsive, accessibility, and progressive enhancement checks", async ({
  browser,
  page,
  baseURL,
}, testInfo) => {
  const origin = baseURL ?? "http://127.0.0.1:4173"
  const external: string[] = []
  const errors = collectPageErrors(page)
  page.on("request", (request) => {
    if (!request.url().startsWith(origin)) external.push(request.url())
  })
  await installCspMonitor(page)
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
    await page.screenshot({ path: testInfo.outputPath(`showcase-${width}.png`), fullPage: true })
    await expectNoOverflow(page)
  }

  await expectNoSeriousA11yViolations(page)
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
  await reducedPage.goto(`${origin}/`, { waitUntil: "networkidle" })
  expect(
    await reducedPage.evaluate(() => getComputedStyle(document.documentElement).scrollBehavior),
  ).toBe("auto")
  await reduced.close()

  const forced = await browser.newContext({
    forcedColors: "active",
    viewport: { width: 1280, height: 900 },
  })
  const forcedPage = await forced.newPage()
  await forcedPage.goto(`${origin}/`, { waitUntil: "networkidle" })
  expect(await forcedPage.locator("canvas[data-chart]").isVisible()).toBe(true)
  await forced.close()

  const noScript = await browser.newContext({
    javaScriptEnabled: false,
    viewport: { width: 375, height: 900 },
  })
  const noScriptPage = await noScript.newPage()
  await noScriptPage.goto(`${origin}/`, { waitUntil: "networkidle" })
  expect(await noScriptPage.locator("main").count()).toBe(1)
  expect(await noScriptPage.locator("nav").count()).toBeGreaterThan(0)
  await noScript.close()
})

test("built showcase passes dark mode visual, switcher, contrast, and axe checks", async ({
  browser,
  baseURL,
}, testInfo) => {
  const origin = baseURL ?? "http://127.0.0.1:4173"
  const darkContext = await browser.newContext({
    colorScheme: "dark",
    viewport: { width: 1280, height: 900 },
  })
  const page = await darkContext.newPage()
  const errors = collectPageErrors(page)
  await installCspMonitor(page)
  await page.goto(`${origin}/`, { waitUntil: "networkidle" })

  expect(await readThemeState(page)).toMatchObject({
    canvas: "#111714",
    chart1: "#4fd180",
    csp: null,
    attr: null,
  })

  for (const width of [375, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 })
    await expect(page.locator("canvas[data-chart]")).toBeVisible()
    await page.screenshot({
      path: testInfo.outputPath(`showcase-dark-${width}.png`),
      fullPage: true,
    })
    await expectNoOverflow(page)
    await expectNoSeriousA11yViolations(page)
  }

  // Manual theme switcher overrides system dark -> light -> dark -> system and persists across reload.
  const switcher = page.getByRole("group", { name: "Theme" })
  await switcher.getByRole("button", { name: "Light" }).click()
  await expect(switcher.getByRole("button", { name: "Light" })).toHaveAttribute(
    "aria-pressed",
    "true",
  )
  expect(await readThemeState(page)).toMatchObject({
    attr: "light",
    stored: "light",
    canvas: "#f8f6f2",
  })

  await page.reload({ waitUntil: "networkidle" })
  expect(await readThemeState(page)).toMatchObject({ attr: "light", canvas: "#f8f6f2" })

  await switcher.getByRole("button", { name: "Dark" }).click()
  await expect(switcher.getByRole("button", { name: "Dark" })).toHaveAttribute(
    "aria-pressed",
    "true",
  )
  expect(await readThemeState(page)).toMatchObject({
    attr: "dark",
    stored: "dark",
    canvas: "#111714",
  })

  await switcher.getByRole("button", { name: "System" }).click()
  await expect(switcher.getByRole("button", { name: "System" })).toHaveAttribute(
    "aria-pressed",
    "true",
  )
  expect(await readThemeState(page)).toMatchObject({
    attr: null,
    stored: null,
    canvas: "#111714",
    csp: null,
  })
  expect(errors).toEqual([])
  await darkContext.close()

  const darkForced = await browser.newContext({
    colorScheme: "dark",
    forcedColors: "active",
    viewport: { width: 1280, height: 900 },
  })
  const darkForcedPage = await darkForced.newPage()
  await darkForcedPage.goto(`${origin}/`, { waitUntil: "networkidle" })
  expect(await darkForcedPage.locator("canvas[data-chart]").isVisible()).toBe(true)

  // Verify forced-colors charts use system CanvasText (high contrast against Canvas) even with manual Dark override.
  await darkForcedPage
    .getByRole("group", { name: "Theme" })
    .getByRole("button", { name: "Dark" })
    .click()
  const forcedChartColors = await darkForcedPage.evaluate(() => {
    const parseRgb = (cssColor: string): [number, number, number] => {
      const match = cssColor.match(/\d+/g)
      return match ? [Number(match[0]), Number(match[1]), Number(match[2])] : [0, 0, 0]
    }
    const canvas = document.querySelector<HTMLCanvasElement>("canvas[data-chart]")
    const ctx = canvas?.getContext("2d")
    if (!canvas || !ctx) return { hasSystemInk: false, hasLowContrastGreen: true }
    const [tr, tg, tb] = parseRgb(getComputedStyle(document.body).color)
    const data = ctx.getImageData(0, 0, canvas.width, canvas.height).data
    let systemInkPixels = 0
    let darkGreenPixels = 0
    for (let i = 0; i < data.length; i += 4) {
      if ((data[i + 3] ?? 0) < 200) continue
      const r = data[i] ?? 0
      const g = data[i + 1] ?? 0
      const b = data[i + 2] ?? 0
      if (Math.abs(r - tr) <= 12 && Math.abs(g - tg) <= 12 && Math.abs(b - tb) <= 12)
        systemInkPixels += 1
      if (Math.abs(r - 79) <= 12 && Math.abs(g - 209) <= 12 && Math.abs(b - 128) <= 12)
        darkGreenPixels += 1
    }
    return {
      hasSystemInk: systemInkPixels > 100,
      hasLowContrastGreen: darkGreenPixels > 20,
    }
  })
  expect(forcedChartColors).toEqual({ hasSystemInk: true, hasLowContrastGreen: false })
  await darkForced.close()
})

test("built manifest references real immutable assets", async () => {
  const manifest = JSON.parse(readFileSync("web/dist/manifest.json", "utf8")) as Record<
    string,
    { file: string; bytes: number; sha256: string }
  >
  for (const key of [
    "app",
    "theme",
    "styles",
    "index",
    "showcase",
    "alpine",
    "htmx",
    "chart",
    "icons",
    "fonts",
  ])
    expect(manifest).toHaveProperty(key)
  for (const [key, asset] of Object.entries(manifest)) {
    const prefix = ["htmx", "alpine", "chart", "icons"].includes(key)
      ? "app"
      : key === "fonts"
        ? "styles"
        : key
    expect(asset.file).toMatch(/^[a-z]+-(?:[A-Z0-9]{8}|[a-f0-9]{16})\.(?:js|css|html)$/)
    expect(asset.file.startsWith(`${prefix}-`)).toBe(true)
    const bytes = readFileSync(`web/dist/${asset.file}`)
    expect(bytes.length).toBeGreaterThan(0)
    expect(bytes.length).toBe(asset.bytes)
    expect(createHash("sha256").update(bytes).digest("hex")).toBe(asset.sha256)
  }
})
