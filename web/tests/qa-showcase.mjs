#!/usr/bin/env node
import { spawnSync } from "node:child_process"

const result = spawnSync(
  "bunx",
  ["playwright", "test", "tests/e2e/showcase.spec.ts", "--project=chromium"],
  { env: process.env, stdio: "inherit" },
)

process.exit(result.status ?? 2)
