#!/usr/bin/env node
import { createHash } from "node:crypto"
import { cp, mkdir, readdir, readFile, rm, writeFile } from "node:fs/promises"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"
import { gzipSync } from "node:zlib"
import { build } from "esbuild"
import { assembleShowcase } from "../showcase/assemble.mjs"

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..")
const dist = join(root, "web", "dist")
const embedded = join(root, "internal", "webassets", "dist")
const digest = (body) => createHash("sha256").update(body).digest("hex")

const main = async () => {
  await rm(dist, { recursive: true, force: true })
  await rm(embedded, { recursive: true, force: true })
  await mkdir(dist, { recursive: true })
  await mkdir(embedded, { recursive: true })
  const result = await build({
    entryPoints: [
      join(root, "web", "src", "app.ts"),
      join(root, "web", "src", "theme.ts"),
      join(root, "web", "src", "styles.css"),
    ],
    bundle: true,
    minify: true,
    metafile: true,
    outdir: dist,
    entryNames: "[name]-[hash]",
    assetNames: "assets/[name]-[hash]",
    format: "iife",
    target: "es2022",
    loader: { ".woff2": "file" },
    logLevel: "warning",
  })
  const outputs = Object.keys(result.metafile.outputs).map((file) =>
    file.slice(file.lastIndexOf("/") + 1),
  )
  const app = outputs.find((file) => file.startsWith("app-"))
  const theme = outputs.find((file) => file.startsWith("theme-"))
  const styles = outputs.find((file) => file.startsWith("styles-"))
  if (!app || !theme || !styles)
    throw new Error("esbuild did not produce app, theme, and styles entries")

  const showcaseBody = await readFile(join(root, "web", "showcase", "showcase.js"))
  const showcase = `showcase-${digest(showcaseBody).slice(0, 16)}.js`
  await writeFile(join(dist, showcase), showcaseBody)
  const sourceHtml = assembleShowcase(join(root, "web", "showcase"))
  const html = sourceHtml
    .replace(
      '<link rel="stylesheet" href="./tokens.css">\n<link rel="stylesheet" href="./primitives.css">',
      `<link rel="stylesheet" href="./${styles}">\n<script src="./${theme}"></script>`,
    )
    .replace(
      '<script src="./showcase.js" defer></script>',
      `<script src="./${app}" defer></script>\n<script src="./${showcase}" defer></script>`,
    )
    .replace(
      '<meta name="description"',
      "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'\">\n<meta name=\"csrf-token\" content=\"showcase-token\">\n<meta name=\"description\"",
    )
    .replace(
      "<body>",
      '<body x-data="fueltrackerShell" data-fueltracker-showcase><span x-cloak class="visually-hidden">Loading</span><section class="panel chart-runtime chart-shell" x-data="statisticsChart" data-chart-payload=\'{"chart":{"points":[{"label":"Aug 1","value":"6.2"},{"label":"Aug 2","value":"6.5"},{"label":"Aug 3","value":"6.4"}]},"rolling":[],"months":[],"odometer":[]}\' aria-labelledby="runtime-chart-title"><h2 class="h2" id="runtime-chart-title">Live economy trend</h2><div class="chart-canvas-wrap"><canvas data-chart="economy" width="800" height="400" role="img" aria-label="Live economy trend chart"></canvas></div></section>',
    )
  const htmlBody = Buffer.from(html)
  const index = `index-${digest(htmlBody).slice(0, 16)}.html`
  await writeFile(join(dist, index), htmlBody)
  await writeFile(join(dist, "index.html"), htmlBody)
  await cp(join(dist, styles), join(dist, "styles.css"))
  await cp(join(dist, app), join(dist, "app.js"))
  await cp(join(dist, theme), join(dist, "theme.js"))

  const manifest = {}
  for (const [logicalName, file] of Object.entries({
    app,
    theme,
    styles,
    htmx: app,
    alpine: app,
    chart: app,
    icons: app,
    fonts: styles,
    showcase,
    index,
  })) {
    const body = await readFile(join(dist, file))
    manifest[logicalName] = {
      file,
      sha256: digest(body),
      bytes: body.byteLength,
      gzipBytes: gzipSync(body, { level: 9, mtime: 0 }).byteLength,
    }
  }
  await writeFile(join(dist, "manifest.json"), `${JSON.stringify(manifest, null, 2)}\n`)
  for (const file of await readdir(dist))
    await cp(join(dist, file), join(embedded, file), { recursive: true })
}

await main()
