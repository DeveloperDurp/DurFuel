import { spawnSync } from "node:child_process"
import { createHash } from "node:crypto"
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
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
  const dist = "internal/webassets/dist"
  const manifest = JSON.parse(readFileSync(join(dist, "manifest.json"), "utf8")) as Record<
    string,
    { file: string; bytes: number; gzipBytes: number; sha256: string }
  >
  const expectedKeys = ["app", "theme", "styles", "showcase", "index"]
  expect(Object.keys(manifest).sort()).toEqual([...expectedKeys].sort())
  let gzipBytes = 0
  for (const key of expectedKeys) {
    const asset = manifest[key]
    expect(asset).toBeDefined()
    if (!asset) continue
    expect(asset.file).toMatch(/^[a-z]+-(?:[A-Z0-9]{8}|[a-f0-9]{16})\.(?:js|css|html)$/)
    expect(asset.file.startsWith(`${key}-`)).toBe(true)
    const bytes = readFileSync(join(dist, asset.file))
    expect(bytes.length).toBeGreaterThan(0)
    expect(bytes.length).toBe(asset.bytes)
    expect(createHash("sha256").update(bytes).digest("hex")).toBe(asset.sha256)
    expect(Number.isFinite(asset.gzipBytes)).toBe(true)
    if (["app", "theme", "styles"].includes(key)) gzipBytes += asset.gzipBytes
  }
  expect(gzipBytes).toBeLessThanOrEqual(250 * 1024)
})

test("mobile showcase keeps navigation and mirrors native invalid and hover states", async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 900 })
  await page.goto("/")
  await expect(page.locator("html")).toHaveAttribute("data-fueltracker-ready", "true")
  await expect
    .soft(page.getByRole("navigation", { name: "Showcase sections" }))
    .toBeVisible({ timeout: 1000 })
  const invalid = page.locator(".check.is-invalid")
  const box = invalid.locator(".check__box")
  const border = await box.evaluate((el) => getComputedStyle(el).borderColor)
  await page
    .locator('.check input[name="c1"]')
    .evaluate((el) => el.setAttribute("aria-invalid", "true"))
  const nativeBox = page.locator('.check input[name="c1"] + .check__box')
  await expect.soft(nativeBox).toHaveCSS("border-color", border, { timeout: 1000 })
  const row = page.locator("#data tr.is-hover")
  const hover = await page
    .locator("#data th")
    .first()
    .evaluate((el) => getComputedStyle(el).backgroundColor)
  await expect(row).toHaveCSS("background-color", hover, { timeout: 1000 })
})

test("checked invalid boxes use the error foreground in both themes", async ({
  page,
}, testInfo) => {
  await page.emulateMedia({ reducedMotion: "reduce" })
  await page.goto("/")
  const invalid = page.locator(".check.is-invalid")
  await invalid.click()
  const mark = invalid.locator(".icon")
  await expect(mark).toBeVisible()
  const theme = page.getByRole("group", { name: "Theme" })
  for (const colorScheme of ["light", "dark"]) {
    await theme.getByRole("button", { name: colorScheme }).click()
    await expect(page.locator("html")).toHaveAttribute("data-theme", colorScheme)
    const error = await page.locator("#c-err").evaluate((el) => getComputedStyle(el).color)
    await expect.soft(mark).toHaveCSS("color", error, { timeout: 1000 })
    await invalid.screenshot({ path: testInfo.outputPath(`invalid-${colorScheme}.png`) })
  }
})

test("toast waits until both pointer and focus have left", async ({ page }) => {
  await page.clock.install()
  await page.goto("/")
  const trigger = page.locator('[data-toast="ok"]')
  await trigger.click()
  const toast = page.locator(".toasts .toast")
  await toast.hover()
  await toast.locator("button").focus()
  await page.mouse.move(0, 0)
  await page.clock.fastForward(6100)
  await expect(toast).not.toHaveClass(/is-leaving/)
  await toast.hover()
  await trigger.focus()
  await page.clock.fastForward(6100)
  await expect(toast).not.toHaveClass(/is-leaving/)
  await page.mouse.move(0, 0)
  await page.clock.fastForward(6100)
  await page.clock.fastForward(250)
  await expect(toast).toHaveCount(0)
})

test("forced colors keep button text on button faces and the legend triangle transparent", async ({
  page,
}) => {
  await page.emulateMedia({ forcedColors: "active" })
  await page.goto("/")
  const colors = await page.evaluate(() => {
    // Chromium's emulated ButtonText and CanvasText can be identical. Distinguish them in the cascade.
    for (const sheet of document.styleSheets) {
      for (const rule of sheet.cssRules) {
        if (!(rule instanceof CSSMediaRule) || !matchMedia(rule.conditionText).matches) continue
        for (const child of rule.cssRules) {
          if (!(child instanceof CSSStyleRule)) continue
          if (child.style.color.toLowerCase() === "buttontext") child.style.color = "green"
          if (child.style.color.toLowerCase() === "canvastext") child.style.color = "red"
        }
      }
    }
    return ["btn--secondary", "btn--ghost", "theme-switcher__btn"].map((name) => {
      const control = document.createElement(name === "theme-switcher__btn" ? "button" : "a")
      control.className = `btn ${name}`
      control.style.forcedColorAdjust = "none"
      document.body.append(control)
      return getComputedStyle(control).color
    })
  })
  expect.soft(colors).toEqual(Array(3).fill("rgb(0, 128, 0)"))
  const triangle = page.locator(".legend__marker--triangle").first()
  await triangle.evaluate((el) => {
    el.style.forcedColorAdjust = "none"
  })
  await expect(triangle).toHaveCSS("background-color", "rgba(0, 0, 0, 0)", { timeout: 1000 })
})

test("design checker rejects raw values beside tokens and direction without language", () => {
  const root = mkdtempSync(join(tmpdir(), "durfuel-design-"))
  try {
    cpSync("DESIGN.md", join(root, "DESIGN.md"))
    const showcase = join(root, "web/showcase")
    cpSync("web/showcase", showcase, { recursive: true })
    const index = join(showcase, "index.html")
    writeFileSync(index, readFileSync(index, "utf8").replace('lang="en"', 'data-lang="en"'))
    writeFileSync(
      join(showcase, "probe.css"),
      ".probe { padding: var(--space-1) 8px; color: rgb(0 1 2); }",
    )
    const result = spawnSync("node", ["web/tests/check-design-system.mjs"], {
      env: { ...process.env, DESIGN_SYSTEM_ROOT: root },
      encoding: "utf8",
    })
    const output = result.stdout + result.stderr
    expect.soft(output).toContain("raw color function")
    expect.soft(output).toContain("raw px value")
    expect.soft(output).toContain("FAIL  document declares language")
    expect(result.status).toBe(1)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
