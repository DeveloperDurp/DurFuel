#!/usr/bin/env node
import { readFileSync } from "node:fs"
import { mkdir, readFile } from "node:fs/promises"
import { createServer } from "node:http"
import { extname, join, normalize } from "node:path"
import { chromium } from "playwright"

const root = join(import.meta.dirname, "..", "dist")
const indexFile = JSON.parse(readFileSync(join(root, "manifest.json"), "utf8")).index.file
const evidence =
  process.env["TASK11_EVIDENCE_DIR"] ??
  join(import.meta.dirname, "..", "..", ".omo", "evidence", "start-work", "task-11-final-confirm2")
const mime = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css",
  ".js": "text/javascript",
  ".woff2": "font/woff2",
  ".json": "application/json",
}
const failures = []
const server = createServer((req, res) => {
  const url = new URL(req.url ?? "/", "http://127.0.0.1")
  const path = normalize(join(root, url.pathname === "/" ? indexFile : url.pathname))
  if (!path.startsWith(root)) return void res.writeHead(403).end()
  if (url.pathname === "/favicon.ico") return void res.writeHead(204).end()
  readFile(path)
    .then((body) =>
      res
        .writeHead(200, {
          "content-type": mime[extname(path)] ?? "application/octet-stream",
        })
        .end(body),
    )
    .catch(() => res.writeHead(404).end())
})

const run = async () => {
  await mkdir(evidence, { recursive: true })
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve))
  const address = server.address()
  if (!address || typeof address === "string") throw new Error("asset QA server did not bind")
  const base = `http://127.0.0.1:${address.port}`
  const browser = await chromium.launch()
  try {
    for (const width of [375, 768, 1280]) {
      const context = await browser.newContext({
        viewport: { width, height: 900 },
      })
      const page = await context.newPage()
      const external = []
      const errors = []
      const csp = []
      page.on("request", (request) => {
        if (!request.url().startsWith(base)) external.push(request.url())
      })
      page.on("pageerror", (error) => errors.push(String(error)))
      page.on("console", (message) => {
        if (message.type() === "error") errors.push(message.text())
      })
      page.on("securitypolicyviolation", (event) => csp.push(event.violatedDirective))
      await page.goto(`${base}/`, { waitUntil: "networkidle" })
      const state = await page.evaluate(() => ({
        ready: document.documentElement.getAttribute("data-fueltracker-ready"),
        alpine: document.body.getAttribute("x-data"),
        chart: document.querySelector("canvas[data-chart]")?.getAttribute("data-chart-ready"),
        chartDisplay: getComputedStyle(document.querySelector("canvas[data-chart]")).display,
        chartSize: (() => {
          const chart = document.querySelector("canvas[data-chart]")
          const rect = chart?.getBoundingClientRect()
          return { width: rect?.width ?? 0, height: rect?.height ?? 0 }
        })(),
        hidden: (() => {
          const cloak = document.querySelector("[x-cloak]")
          return cloak ? getComputedStyle(cloak).display : "removed"
        })(),
        overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      }))
      if (external.length) failures.push(`${width}: external request ${external.join(",")}`)
      if (errors.length) failures.push(`${width}: browser errors ${errors.join("; ")}`)
      if (csp.length) failures.push(`${width}: CSP violations ${csp.join(",")}`)
      if (
        state.ready !== "true" ||
        state.alpine !== "fueltrackerShell" ||
        state.chart !== "true" ||
        state.chartDisplay === "none" ||
        state.chartSize.width <= 0 ||
        state.chartSize.height <= 0
      )
        failures.push(`${width}: runtime state ${JSON.stringify(state)}`)
      if (!(state.hidden === "none" || state.hidden === "removed") || state.overflow > 1)
        failures.push(`${width}: visual state ${JSON.stringify(state)}`)
      await page.screenshot({
        path: join(evidence, `showcase-${width}.png`),
        fullPage: true,
        animations: "disabled",
      })
      await context.close()
    }
    const noScriptContext = await browser.newContext({
      viewport: { width: 375, height: 900 },
      javaScript: false,
    })
    const noScriptPage = await noScriptContext.newPage()
    await noScriptPage.goto(`${base}/`, { waitUntil: "networkidle" })
    const noScriptState = await noScriptPage.evaluate(() => ({
      main: document.querySelectorAll("main").length,
      nav: document.querySelectorAll("nav").length,
      unnamedButtons: [...document.querySelectorAll("button")].filter(
        (button) => !button.textContent?.trim() && !button.getAttribute("aria-label"),
      ).length,
    }))
    if (noScriptState.main !== 1 || noScriptState.nav < 1 || noScriptState.unnamedButtons)
      failures.push(`no-js baseline ${JSON.stringify(noScriptState)}`)
    await noScriptContext.close()
    const reducedContext = await browser.newContext({
      viewport: { width: 375, height: 900 },
      reducedMotion: "reduce",
    })
    const reducedPage = await reducedContext.newPage()
    await reducedPage.goto(`${base}/`, { waitUntil: "networkidle" })
    const motion = await reducedPage.evaluate(() => ({
      behavior: getComputedStyle(document.documentElement).scrollBehavior,
      transition: getComputedStyle(document.querySelector(".btn")).transitionDuration,
    }))
    if (motion.behavior !== "auto" || Number.parseFloat(motion.transition) > 0.02)
      failures.push(`reduced motion ${JSON.stringify(motion)}`)
    await reducedContext.close()
    const keyboardContext = await browser.newContext({ viewport: { width: 1280, height: 900 } })
    const keyboardPage = await keyboardContext.newPage()
    await keyboardPage.goto(`${base}/`, { waitUntil: "networkidle" })
    await keyboardPage.keyboard.press("Tab")
    const firstFocus = await keyboardPage.evaluate(() =>
      document.activeElement?.textContent?.trim(),
    )
    if (firstFocus !== "Skip to showcase content")
      failures.push(`keyboard skip link ${JSON.stringify(firstFocus)}`)
    await keyboardPage.focus("[data-dialog-open]")
    await keyboardPage.keyboard.press("Enter")
    const dialogOpen = await keyboardPage.evaluate(
      () => document.getElementById("delete-dialog")?.open,
    )
    if (!dialogOpen) failures.push("keyboard dialog did not open")
    await keyboardPage.keyboard.press("Escape")
    const focusRestored = await keyboardPage.evaluate(
      () => document.activeElement === document.querySelector("[data-dialog-open]"),
    )
    if (!focusRestored) failures.push("keyboard dialog focus was not restored")
    await keyboardPage.focus("#tab-overview")
    await keyboardPage.keyboard.press("ArrowRight")
    const tabState = await keyboardPage.evaluate(() => ({
      active: document.activeElement?.id,
      selected: document.querySelector('[role="tab"][aria-selected="true"]')?.id,
    }))
    if (tabState.active !== "tab-history" || tabState.selected !== "tab-history")
      failures.push(`keyboard tabs ${JSON.stringify(tabState)}`)
    await keyboardContext.close()
  } finally {
    await browser.close()
    server.close()
  }
  console.log(`asset QA: ${failures.length ? "red" : "green"}`)
  for (const failure of failures) console.log(`FAIL  ${failure}`)
  process.exit(failures.length ? 1 : 0)
}

run().catch((error) => {
  server.close()
  console.error(error)
  process.exit(2)
})
