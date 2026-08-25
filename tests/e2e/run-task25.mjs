import { spawnSync } from "node:child_process"
import { mkdirSync } from "node:fs"

const root = new URL("../..", import.meta.url).pathname
const evidenceRoot = process.env["TASK25_EVIDENCE_ROOT"] ?? ".omo/evidence/start-work/task-25-fix"
const runs = [
  { port: process.env["TASK25_PORT"] ?? "4195", evidence: `${evidenceRoot}/run-1` },
  { port: process.env["TASK25_PORT_2"] ?? "4196", evidence: `${evidenceRoot}/run-2` },
]

for (const run of runs) {
  mkdirSync(`${root}/${run.evidence}`, { recursive: true })
  const result = spawnSync(
    "node_modules/.bin/playwright",
    ["test", "--config=playwright.task25.config.ts"],
    {
      cwd: root,
      env: { ...process.env, TASK25_PORT: run.port, TASK25_EVIDENCE_DIR: run.evidence },
      stdio: "inherit",
    },
  )
  if (result.status !== 0) process.exit(result.status ?? 1)
}
