#!/usr/bin/env node
import { spawnSync } from "node:child_process"

const build = spawnSync("bun", ["run", "build"], { env: process.env, stdio: "inherit" })
if (build.status !== 0) process.exit(build.status ?? 2)

const result = spawnSync(
  "bunx",
  ["--no-install", "playwright", "test", "tests/e2e/showcase.spec.ts", "--project=showcase"],
  { env: process.env, stdio: "inherit" },
)

process.exit(result.status ?? 2)
