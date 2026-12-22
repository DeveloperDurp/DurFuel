#!/usr/bin/env node
/**
 * Structural design-system checker for the Task 6 primitive showcase.
 *
 * Verifies, without a browser:
 *  1. DESIGN.md exists and carries every mandated section.
 *  2. The standalone showcase files exist.
 *  3. Token discipline: no raw color/font-family/px values outside tokens.css
 *     (breakpoint @media lines are mechanics and exempt).
 *  4. Required token families exist in tokens.css.
 *  5. Every required primitive and state hook is present in the showcase HTML.
 *  6. Content-stress probes (long label, unbroken string, CJK) exist.
 *  7. Strict-CSP posture: no inline <script> or style="" attributes.
 *  8. WCAG AA contrast for the declared text/action color pairs.
 *
 * Exit 0 = green, exit 1 = one or more structural failures.
 */
import { existsSync, readdirSync, readFileSync } from "node:fs"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { assembleShowcase } from "../showcase/assemble.mjs"
import {
  contrastPairs,
  darkColorTokens,
  primitiveStates,
  requiredTokens,
} from "./design-system-data.mjs"

const root =
  process.env.DESIGN_SYSTEM_ROOT ?? join(dirname(fileURLToPath(import.meta.url)), "..", "..")
const failures = []
const ok = []
const check = (cond, label) => (cond ? ok.push(label) : failures.push(label))

const read = (rel) => {
  const p = join(root, rel)
  return existsSync(p) ? readFileSync(p, "utf8") : null
}

/* ---------- 1. DESIGN.md sections ---------- */
const design = read("DESIGN.md")
check(design !== null, "DESIGN.md exists at repository root")
if (design) {
  const sections = [
    ["## 0. Research Log", "research log"],
    ["## 1. Atmosphere & Identity", "atmosphere"],
    ["### Principles", "principles"],
    ["## 2. Color", "color tokens"],
    ["### Token Contract", "token contract"],
    ["## 3. Typography", "typography"],
    ["## 4. Spacing & Layout", "spacing"],
    ["## 5. Components", "primitive catalogue"],
    ["## 6. Motion & Interaction", "motion"],
    ["## 7. Depth & Surface", "depth strategy"],
    ["### Elevation", "elevation"],
    ["## 8. Accessibility Constraints & Accepted Debt", "a11y + debt"],
    ["## 9. Responsive Behavior", "responsive behavior"],
    ["## 10. Handoff", "handoff"],
  ]
  for (const [needle, label] of sections)
    check(design.includes(needle), `DESIGN.md contains ${label}`)
  for (const word of [
    "chart-point/table-row",
    "reduced motion",
    "44px",
    "prefers-color-scheme: dark",
  ])
    check(design.toLowerCase().includes(word.toLowerCase()), `DESIGN.md mentions ${word}`)
  check(
    !design.includes("Dark theme tokens not yet defined"),
    "DESIGN.md removed deferred dark-theme accepted-debt entry",
  )
}

/* ---------- 2. Showcase files ---------- */
const tokens = read("web/showcase/tokens.css")
const html = existsSync(join(root, "web", "showcase", "index.html"))
  ? assembleShowcase(join(root, "web", "showcase"))
  : null
check(tokens !== null, "web/showcase/tokens.css exists")
check(read("web/showcase/primitives.css") !== null, "web/showcase/primitives.css exists")
check(html !== null, "web/showcase/index.html exists")
check(
  read("web/showcase/showcase.js") !== null,
  "web/showcase/showcase.js exists (CSP-safe external JS)",
)

/* ---------- 3. Required token families ---------- */
if (tokens)
  for (const t of requiredTokens) check(tokens.includes(`${t}:`), `tokens.css defines ${t}`)

/* ---------- 4. Token discipline outside tokens.css ---------- */
const stripCssComments = (text) => text.replace(/\/\*[\s\S]*?\*\//g, "")
const scanFile = (rel, text) => {
  if (!text) return
  const lines = stripCssComments(text).split("\n")
  lines.forEach((line, i) => {
    const at = `${rel}:${i + 1}`
    const trimmed = line.trim()
    if (/(?<![\w-])#[0-9a-fA-F]{3,8}\b/.test(line))
      failures.push(`${at} raw hex color outside tokens.css`)
    if (/\b(?:rgb|hsl|oklch|oklab)\(/.test(line) && !/var\(/.test(line))
      failures.push(`${at} raw color function outside tokens.css`)
    if (/font-family\s*:[^;]*"/.test(line) || (/font-family\s*:/.test(line) && !/var\(/.test(line)))
      failures.push(`${at} font-family not token-driven`)
    if (
      /[0-9]px/.test(line) &&
      !trimmed.startsWith("@media") &&
      !/var\([^)]*\)/.test(trimmed.replace(/[0-9]px/g, ""))
    )
      failures.push(`${at} raw px value outside tokens.css (@media lines exempt)`)
  })
}
const cssDir = join(root, "web", "showcase")
if (existsSync(cssDir)) {
  for (const directory of [cssDir, join(cssDir, "partials")]) {
    if (!existsSync(directory)) continue
    for (const name of readdirSync(directory)) {
      if (name.endsWith(".css") && name !== "tokens.css") {
        const rel = directory === cssDir ? `web/showcase/${name}` : `web/showcase/partials/${name}`
        scanFile(rel, read(rel))
      }
    }
  }
}
const srcCssDir = join(root, "web", "src")
if (existsSync(srcCssDir)) {
  for (const name of readdirSync(srcCssDir)) {
    if (name.endsWith(".css")) {
      const rel = `web/src/${name}`
      scanFile(rel, read(rel))
    }
  }
}
if (html) {
  check(!/<script(?![^>]*\bsrc=)[^>]*>/i.test(html), "index.html has no inline <script> blocks")
  check(!/\sstyle="/i.test(html), 'index.html has no style="" attributes')
  check(
    !/#[0-9a-fA-F]{3,8}\b/.test(html.replace(/content="[^"]*"/g, "")),
    "index.html uses no raw hex colors",
  )
  check(
    !/\b(?:gradient|backdrop-filter|filter:\s*blur)/i.test(html),
    "index.html has no glass or gradients",
  )
}

/* ---------- 5. Primitive + state coverage ---------- */
if (html) {
  const stateEvidence = {
    default: /data-state="default"/,
    hover: /(?:data-state="hover"|class="[^"]*\bis-hover\b)/,
    focus: /(?:data-state="focus"|class="[^"]*\bis-focus\b)/,
    active:
      /(?:data-state="active"|class="[^"]*\bis-active\b|aria-current="page"|aria-selected="true")/,
    disabled:
      /(?:data-state="disabled"|class="[^"]*\bis-disabled\b|\sdisabled(?:[=> ])|aria-disabled="true")/,
    invalid: /(?:data-state="invalid"|class="[^"]*\bis-invalid\b|aria-invalid="true")/,
    loading: /(?:data-state="loading"|class="[^"]*\bis-loading\b|aria-busy="true")/,
  }
  for (const [primitive, states] of Object.entries(primitiveStates)) {
    const marker = `data-primitive="${primitive}"`
    const start = html.indexOf(marker)
    check(start >= 0, `showcase includes ${primitive} primitive`)
    if (start < 0) continue
    const next = html.indexOf('data-primitive="', start + marker.length)
    const block = html.slice(start, next < 0 ? undefined : next)
    for (const state of states)
      check(stateEvidence[state].test(block), `${primitive} demonstrates ${state} state`)
  }
  /* 6. content stress probes */
  check(/[぀-ヿ一-鿿가-힯]/.test(html), "showcase carries CJK content probe")
  check(html.includes("probe-long"), "showcase carries long-label probe")
  check(html.includes("probe-unbroken"), "showcase carries unbroken-string probe")
  check(html.includes('dir="ltr"') || html.includes("<html lang="), "document declares language")
}

/* ---------- 7. Contrast (WCAG AA — light and dark themes) ---------- */
const lum = (hex) => {
  const c = hex.replace("#", "")
  const f = (i) => {
    const v = parseInt(c.slice(i, i + 2), 16) / 255
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  }
  return 0.2126 * f(0) + 0.7152 * f(2) + 0.0722 * f(4)
}
const ratio = (a, b) => {
  const [x, y] = [lum(a), lum(b)].sort((m, n) => n - m)
  return (x + 0.05) / (y + 0.05)
}
const extractBlock = (css, selectorPattern) => {
  if (!css) return null
  const match = css.match(selectorPattern)
  return match ? match[1] : null
}
const parseTokenValues = (block) => {
  const map = new Map()
  if (!block) return map
  for (const match of block.matchAll(/(--[a-z0-9-]+)\s*:\s*([^;]+);/gi)) {
    map.set(match[1], match[2].trim().toLowerCase())
  }
  return map
}
const cleanTokens = tokens ? stripCssComments(tokens) : null
const lightBlock = extractBlock(cleanTokens, /(?:^|\n)\s*:root\s*\{([^}]*)\}/)
const darkAttrBlock = extractBlock(cleanTokens, /:root\[data-theme="dark"\]\s*\{([^}]*)\}/)
const darkMediaBlock = extractBlock(
  cleanTokens,
  /@media\s*\(\s*prefers-color-scheme\s*:\s*dark\s*\)\s*\{\s*:root:not\(\[data-theme="light"\]\)\s*\{([^}]*)\}/,
)
check(lightBlock !== null, "tokens.css defines :root light theme block")
check(darkAttrBlock !== null, 'tokens.css defines :root[data-theme="dark"] block')
check(
  darkMediaBlock !== null,
  'tokens.css defines @media (prefers-color-scheme: dark) :root:not([data-theme="light"]) block',
)
check(
  lightBlock?.includes("color-scheme: light") ?? false,
  "light theme declares color-scheme: light",
)
check(
  darkAttrBlock?.includes("color-scheme: dark") ?? false,
  'dark [data-theme="dark"] block declares color-scheme: dark',
)
check(
  darkMediaBlock?.includes("color-scheme: dark") ?? false,
  "dark prefers-color-scheme block declares color-scheme: dark",
)

const lightMap = parseTokenValues(lightBlock)
const darkAttrMap = parseTokenValues(darkAttrBlock)
const darkMediaMap = parseTokenValues(darkMediaBlock)

for (const token of darkColorTokens) {
  const attrVal = darkAttrMap.get(token)
  const mediaVal = darkMediaMap.get(token)
  check(attrVal !== undefined, `dark [data-theme="dark"] defines ${token}`)
  check(mediaVal !== undefined, `dark prefers-color-scheme defines ${token}`)
  if (attrVal !== undefined && mediaVal !== undefined) {
    check(attrVal === mediaVal, `dark blocks agree on ${token} (${attrVal} vs ${mediaVal})`)
  }
  if (design && attrVal?.startsWith("#")) {
    check(
      design.toLowerCase().includes(attrVal),
      `DESIGN.md documents dark token ${token} (${attrVal})`,
    )
  }
}

const isHex = (v) => typeof v === "string" && /^#[0-9a-f]{6}$/i.test(v)
const checkThemeContrast = (themeName, tokenMap) => {
  for (const [fg, bg, min, label] of contrastPairs) {
    const f = tokenMap.get(fg)
    const b = tokenMap.get(bg)
    if (!isHex(f) || !isHex(b)) {
      failures.push(`contrast (${themeName}): missing hex token for ${label} (${fg}/${bg})`)
      continue
    }
    check(
      ratio(f, b) >= min,
      `contrast (${themeName}) ${label} >= ${min} (got ${ratio(f, b).toFixed(2)})`,
    )
  }
}
checkThemeContrast("light", lightMap)
checkThemeContrast("dark", darkAttrMap)

/* ---------- report ---------- */
console.log(`design-system checker: ${ok.length} passed, ${failures.length} failed`)
for (const f of failures) console.log(`FAIL  ${f}`)
if (process.env.VERBOSE) for (const o of ok) console.log(`ok    ${o}`)
process.exit(failures.length ? 1 : 0)
