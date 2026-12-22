#!/usr/bin/env node
import { existsSync, readFileSync } from "node:fs"
import { join } from "node:path"

const root = join(import.meta.dirname, "..", "..")
const dist = join(root, "web", "dist")
const manifestPath = join(dist, "manifest.json")
const failures = []

if (!existsSync(manifestPath)) failures.push("web/dist/manifest.json is missing")
if (!existsSync(dist)) failures.push("web/dist is missing")

if (existsSync(manifestPath)) {
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"))
  for (const [logicalName, asset] of Object.entries(manifest)) {
    if (!asset.file || !existsSync(join(dist, asset.file)))
      failures.push(`${logicalName} does not reference a real output file`)
    if (!/[-_A-Za-z0-9]{8,}\.(?:html|js|css|woff2)$/.test(asset.file ?? ""))
      failures.push(`${logicalName} is not immutable-hashed: ${asset.file}`)
  }
  if (
    !manifest.app ||
    !manifest.theme ||
    !manifest.styles ||
    !manifest.htmx ||
    !manifest.alpine ||
    !manifest.chart
  )
    failures.push("manifest is missing a required runtime entry")
  const bundleSize =
    (manifest.app?.gzipBytes ?? 0) +
    (manifest.theme?.gzipBytes ?? 0) +
    (manifest.styles?.gzipBytes ?? 0)
  if (bundleSize > 250 * 1024)
    failures.push(`application JS+CSS gzip budget exceeded: ${bundleSize} bytes`)
}

console.log(`asset checker: ${failures.length ? "red" : "green"}`)
for (const failure of failures) console.log(`FAIL  ${failure}`)
process.exit(failures.length ? 1 : 0)
