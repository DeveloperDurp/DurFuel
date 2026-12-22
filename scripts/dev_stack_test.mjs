// Real two-worktree isolated demo stacks, demo seeding, restart, security boundaries, and T3 settle teardown checks.
import assert from "node:assert/strict"
import { spawn } from "node:child_process"
import { randomBytes } from "node:crypto"
import {
  access,
  chmod,
  copyFile,
  mkdir,
  mkdtemp,
  readFile,
  realpath,
  rename,
  symlink,
  unlink,
  writeFile,
} from "node:fs/promises"
import http from "node:http"
import { tmpdir } from "node:os"
import { dirname, join, resolve } from "node:path"
import { fileURLToPath } from "node:url"

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..")
const launcher = join(root, "scripts/dev_stack.sh")
const threadLauncher = join(root, "scripts/dev_stack_thread.sh")

async function exists(path) {
  try {
    await access(path)
    return true
  } catch {
    return false
  }
}

async function resolveRuntime() {
  if (process.env.DEV_STACK_RUNTIME) {
    const runtime = process.env.DEV_STACK_RUNTIME
    const envDocker = process.env.DOCKER_HOST?.startsWith("unix://")
      ? process.env.DOCKER_HOST.slice("unix://".length)
      : ""
    const socket =
      process.env.DEV_STACK_SOCKET ||
      (runtime === "podman"
        ? `${process.env.XDG_RUNTIME_DIR || `/run/user/${process.getuid()}`}/podman/podman.sock`
        : envDocker || "/var/run/docker.sock")
    return { runtime, socket }
  }
  const envDocker = process.env.DOCKER_HOST?.startsWith("unix://")
    ? process.env.DOCKER_HOST.slice("unix://".length)
    : ""
  if (envDocker && (await exists(envDocker))) {
    return { runtime: "docker", socket: envDocker }
  }
  const podmanSocket = `${process.env.XDG_RUNTIME_DIR || `/run/user/${process.getuid()}`}/podman/podman.sock`
  if (await exists(podmanSocket)) {
    return { runtime: "podman", socket: podmanSocket }
  }
  return { runtime: "docker", socket: "/var/run/docker.sock" }
}

const { runtime, socket } = await resolveRuntime()
const engineArgs =
  runtime === "podman" ? ["--remote", `--url=unix://${socket}`] : [`--host=unix://${socket}`]
const env = { ...process.env, DEV_STACK_RUNTIME: runtime, DEV_STACK_SOCKET: socket }
const directory = await realpath(
  await mkdtemp(join(process.env.DEV_STACK_TEST_PARENT || tmpdir(), "durfuel-stack-test-")),
)
await chmod(directory, 0o700)
console.log(`Stack regression state: ${directory}`)

const worktrees = []
const activeTasks = new Set()
// Track every stack state directory (and optional owner worktree) from before launch until confirmed down.
const liveStacks = new Map()
let fixtureImage
let phase = "setup"
let interrupted = false
let cleanupPromise = null

function start(command, args, options = {}) {
  const { allowDuringCleanup = false, ...spawnOptions } = options
  if (interrupted && !allowDuringCleanup) {
    throw new Error("Test runner interrupted")
  }
  const child = spawn(command, args, { env, cwd: root, detached: true, ...spawnOptions })
  let stdout = ""
  let stderr = ""
  child.stdout?.on("data", (chunk) => {
    stdout += chunk
  })
  child.stderr?.on("data", (chunk) => {
    stderr += chunk
  })
  let task
  const done = new Promise((resolveResult, reject) => {
    child.once("error", (err) => {
      activeTasks.delete(task)
      reject(err)
    })
    child.once("close", (code, signal) => {
      activeTasks.delete(task)
      resolveResult({ code, signal, stdout, stderr })
    })
  })
  task = { child, done, allowDuringCleanup }
  activeTasks.add(task)
  return task
}

async function run(command, args, options) {
  const result = await start(command, args, options).done
  assert.equal(
    result.code,
    0,
    `${command} ${args.join(" ")} failed (exit=${result.code}): ${result.stderr}`,
  )
  return result.stdout
}

const engine = (...args) => run(runtime, [...engineArgs, ...args])
const cleanupRun = (command, args, options = {}) =>
  run(command, args, { ...options, allowDuringCleanup: true })
const cleanupEngine = (...args) => cleanupRun(runtime, [...engineArgs, ...args])
const record = async (state) => JSON.parse(await readFile(join(state, "connection.json"), "utf8"))
const appName = (stack) => `${stack.stack_id}-app`
const postgresName = (stack) => `${stack.stack_id}-postgres`
const stackFilter = (stack) => `label=io.durfuel.dev-stack=${stack.stack_id}`

function trackStack(stateDir, ownerWorktree = "") {
  liveStacks.set(stateDir, { stateDir, ownerWorktree })
}

function untrackStack(stateDir) {
  liveStacks.delete(stateDir)
}

async function tearDownStack(stateDir, ownerWorktree = "", { allowDuringCleanup = false } = {}) {
  const extraEnv = ownerWorktree ? { DEV_STACK_OWNER_WORKTREE: ownerWorktree } : {}
  await run(launcher, ["down", stateDir], {
    env: { ...env, ...extraEnv },
    allowDuringCleanup,
  })
  untrackStack(stateDir)
}

async function terminateActiveChildren() {
  for (let round = 0; round < 3; round += 1) {
    const snapshot = [...activeTasks].filter((task) => !task.allowDuringCleanup)
    if (snapshot.length === 0) return
    const sig = round === 0 ? "SIGTERM" : "SIGKILL"
    for (const task of snapshot) {
      try {
        process.kill(-task.child.pid, sig)
      } catch {
        // Already exited.
      }
    }
    await Promise.race([
      Promise.allSettled(snapshot.map((task) => task.done)),
      new Promise((resolveWait) => setTimeout(resolveWait, round === 0 ? 25000 : 3000)),
    ])
  }
}

async function recoverPendingWorktreeRegistrations() {
  // Recover any thread stack registered before interruption without overwriting known owners.
  for (const source of [...worktrees]) {
    const regPath = join(source, ".local/dev-stack.json")
    try {
      if (await exists(regPath)) {
        const reg = JSON.parse(await readFile(regPath, "utf8"))
        if (
          typeof reg.state_dir === "string" &&
          reg.state_dir.startsWith("/") &&
          reg.source_dir === source &&
          !liveStacks.has(reg.state_dir)
        ) {
          trackStack(reg.state_dir, source)
        }
      }
    } catch {
      // Best-effort registration recovery.
    }
  }
}

async function cleanupAll() {
  if (cleanupPromise) return cleanupPromise
  cleanupPromise = (async () => {
    await terminateActiveChildren()
    await recoverPendingWorktreeRegistrations()
    for (const { stateDir, ownerWorktree } of [...liveStacks.values()]) {
      try {
        if (await exists(join(stateDir, "connection.json"))) {
          const current = await record(stateDir)
          if (current.status !== "down") {
            await tearDownStack(stateDir, ownerWorktree, { allowDuringCleanup: true })
          } else {
            untrackStack(stateDir)
          }
        }
      } catch {
        // Best-effort teardown on failure/interrupt.
      }
    }
    if (fixtureImage) {
      try {
        await cleanupEngine("image", "rm", "--no-prune", fixtureImage)
        fixtureImage = null
      } catch {
        // Best-effort cleanup.
      }
    }
    for (const source of [...worktrees]) {
      try {
        await cleanupRun("git", ["worktree", "unlock", source])
        await cleanupRun("git", ["worktree", "remove", "--force", source])
      } catch {
        // Best-effort cleanup.
      }
    }
  })()
  return cleanupPromise
}

for (const [signal, exitCode] of [
  ["SIGINT", 130],
  ["SIGTERM", 143],
]) {
  process.once(signal, () => {
    interrupted = true
    console.error(`Stack regression interrupted by ${signal}; running bounded teardown...`)
    cleanupAll().finally(() => process.exit(exitCode))
  })
}

async function launch(state, source, image, extraEnv = {}) {
  if (interrupted) throw new Error("Test runner interrupted")
  trackStack(state, extraEnv.DEV_STACK_OWNER_WORKTREE || "")
  const result = await start(launcher, ["up", state], {
    env: { ...env, DEV_STACK_SOURCE: source, DEV_STACK_IMAGE: image, ...extraEnv },
  }).done
  await writeFile(`${state}.startup.log`, result.stderr, { mode: 0o600 })
  if (result.code !== 0) {
    if (!(await exists(join(state, "connection.json")))) {
      untrackStack(state)
    }
    assert.equal(result.code, 0, `Launch failed (${state}.startup.log): ${result.stderr}`)
  }
  const stack = await record(state)
  assert.deepEqual(
    JSON.parse(result.stdout),
    stack,
    "Connection output must contain only the JSON record",
  )
  return stack
}

function request(baseUrl, path, { method = "GET", headers = {}, body } = {}) {
  const url = new URL(path, baseUrl)
  return new Promise((resolveResponse, reject) => {
    const req = http.request(url, { method, headers, family: 4 }, (res) => {
      let data = ""
      res.on("data", (chunk) => {
        data += chunk
      })
      res.on("end", () => resolveResponse({ status: res.statusCode, headers: res.headers, data }))
    })
    req.setTimeout(5000, () => req.destroy(new Error("HTTP deadline")))
    req.on("error", reject)
    req.end(body)
  })
}

async function waitFor(check, message, attempts = 120) {
  for (let i = 0; i < attempts; i += 1) {
    if (await check()) return
    await new Promise((resolveWait) => setTimeout(resolveWait, 250))
  }
  throw new Error(message)
}

async function healthy(stack) {
  await waitFor(async () => {
    try {
      return (await request(stack.url, "/health/ready")).status === 200
    } catch {
      return false
    }
  }, `Stack ${stack.stack_id} did not become ready`)
}

async function assertGone(stack) {
  for (const kind of ["container", "volume", "network", "image"]) {
    const all = ["container", "image"].includes(kind) ? ["--all"] : []
    assert.equal(
      (await engine(kind, "ls", ...all, "--quiet", "--filter", stackFilter(stack))).trim(),
      "",
      `${kind} leaked for ${stack.stack_id}`,
    )
  }
}

function mergeCookies(jar, setCookieHeaders = []) {
  for (const raw of setCookieHeaders) {
    const [pair] = raw.split(";")
    const eq = pair.indexOf("=")
    if (eq > 0) {
      jar.set(pair.slice(0, eq).trim(), pair.slice(eq + 1).trim())
    }
  }
}

function cookieHeader(jar) {
  return [...jar.entries()].map(([k, v]) => `${k}=${v}`).join("; ")
}

async function verifySeededDemoLogin(stack) {
  assert.equal(stack.seeded, true)
  assert.ok(stack.demo_login_file)
  const login = JSON.parse(await readFile(stack.demo_login_file, "utf8"))
  assert.ok(login.email && login.password)

  const jar = new Map()
  const loginPage = await request(stack.url, "/login")
  assert.equal(loginPage.status, 200)
  mergeCookies(jar, loginPage.headers["set-cookie"])
  const csrf = jar.get("csrf_token")
  assert.ok(csrf, "Missing csrf_token cookie on GET /login")

  const form = new URLSearchParams({
    csrf_token: csrf,
    email: login.email,
    password: login.password,
  }).toString()
  const loginPost = await request(stack.url, "/login", {
    method: "POST",
    headers: {
      "Content-Type": "application/x-www-form-urlencoded",
      Origin: stack.url,
      Cookie: cookieHeader(jar),
    },
    body: form,
  })
  assert.equal(loginPost.status, 303, `Expected 303 from login, got ${loginPost.status}`)
  assert.equal(loginPost.headers.location, "/dashboard")
  mergeCookies(jar, loginPost.headers["set-cookie"])
  assert.ok(jar.get("session"), "Missing session cookie after login")

  const dashboard = await request(stack.url, "/dashboard", {
    headers: { Cookie: cookieHeader(jar) },
  })
  assert.equal(dashboard.status, 200)
  assert.ok(dashboard.data.includes("Daily Commuter"))
  assert.ok(dashboard.data.includes("Weekend Truck"))

  const vehicles = await request(stack.url, "/vehicles", {
    headers: { Cookie: cookieHeader(jar) },
  })
  assert.equal(vehicles.status, 200)
  const vehicleIds = [
    ...new Set([...vehicles.data.matchAll(/\/vehicles\/([0-9a-f-]{36})\/edit/g)].map((m) => m[1])),
  ]
  assert.equal(vehicleIds.length, 2, `Expected 2 seeded vehicles, found ${vehicleIds.length}`)

  let sawOutbackEntries = false
  let sawMaverickEntries = false
  for (const vehicleId of vehicleIds) {
    const entries = await request(stack.url, `/vehicles/${vehicleId}/fuel-entries`, {
      headers: { Cookie: cookieHeader(jar) },
    })
    assert.equal(entries.status, 200)
    if (
      entries.data.includes("6 shown") &&
      entries.data.includes("30110") &&
      entries.data.includes("28420")
    ) {
      sawOutbackEntries = true
    }
    if (
      entries.data.includes("3 shown") &&
      entries.data.includes("12158") &&
      entries.data.includes("11420")
    ) {
      sawMaverickEntries = true
    }

    const stats = await request(stack.url, `/vehicles/${vehicleId}/statistics`, {
      headers: { Cookie: cookieHeader(jar) },
    })
    assert.equal(stats.status, 200)
  }
  assert.ok(sawOutbackEntries, "Seeded Daily Commuter fill-up rows not found")
  assert.ok(sawMaverickEntries, "Seeded Weekend Truck fill-up rows not found")

  return login
}

try {
  phase = "worktrees"
  for (const lane of ["a", "b"]) {
    const source = join(directory, `worktree-${lane}`)
    await run("git", ["worktree", "add", "--detach", "--lock", source, "HEAD"])
    worktrees.push(source)
    // Support running tests before the new scripts are committed to HEAD.
    const scriptsDir = join(source, "scripts")
    await mkdir(scriptsDir, { recursive: true })
    for (const scriptName of ["dev_stack.sh", "dev_stack_thread.sh"]) {
      const target = join(scriptsDir, scriptName)
      if (!(await exists(target))) {
        await copyFile(join(root, "scripts", scriptName), target)
        await chmod(target, 0o755)
      }
    }
  }

  phase = "warm-image"
  let baseImage = process.env.DEV_STACK_IMAGE
  if (!baseImage) {
    const warm = await launch(join(directory, "warm"), root, "", { DEV_STACK_SEED: "0" })
    baseImage = `localhost/durfuel-stack-fixture:${randomBytes(12).toString("hex")}`
    fixtureImage = baseImage
    await engine("tag", `localhost/${warm.stack_id}:dev`, baseImage)
    await tearDownStack(warm.state_dir)
  }

  phase = "concurrent-launch"
  const launchResults = await Promise.allSettled(
    worktrees.map((source, i) => launch(join(directory, i ? "b" : "a"), source, baseImage)),
  )
  const failedLaunch = launchResults.find((result) => result.status === "rejected")
  if (failedLaunch) throw failedLaunch.reason
  const [a, b] = launchResults.map((result) => result.value)
  assert.notEqual(a.stack_id, b.stack_id)
  assert.notEqual(a.port, b.port)
  assert.notEqual(a.url, b.url)
  assert.notEqual(a.mailpit_url, b.mailpit_url)
  for (const secretFile of ["postgres-password", "session-secret", "csrf-secret"]) {
    assert.notEqual(
      await readFile(join(a.state_dir, secretFile), "utf8"),
      await readFile(join(b.state_dir, secretFile), "utf8"),
    )
  }

  phase = "isolation-and-demo"
  for (const stack of [a, b]) {
    assert.equal((await request(stack.url, "/health/live")).status, 200)
    assert.equal((await request(stack.url, "/health/ready")).status, 200)
    assert.equal((await request(stack.url, "/api/openapi.yaml")).status, 200)
    assert.equal((await request(stack.url, "/api/v1/me")).status, 401)
    assert.equal((await request(stack.mailpit_url, "/api/v1/info")).status, 200)
    // Security boundary rejects mismatched Host headers.
    assert.equal(
      (await request(stack.url, "/health/live", { headers: { Host: "evil.example:8080" } })).status,
      400,
    )

    const login = await verifySeededDemoLogin(stack)
    const appInspect = JSON.parse(await engine("container", "inspect", appName(stack)))[0]
    const appEnvText = (appInspect.Config.Env || []).join("\n")
    for (const secretKey of ["DATABASE_URL=", "SESSION_SECRET=", "CSRF_SECRET="]) {
      assert.ok(!appEnvText.includes(secretKey), `App container env exposed ${secretKey}`)
    }
    const pgInspect = JSON.parse(await engine("container", "inspect", postgresName(stack)))[0]
    const pgEnvText = (pgInspect.Config.Env || []).join("\n")
    assert.ok(
      !pgEnvText.includes("POSTGRES_PASSWORD="),
      "PostgreSQL container env exposed POSTGRES_PASSWORD",
    )

    // Volumes must carry independent creation IDs matching their io.durfuel.dev-volume-id labels.
    const pgVolName = `${stack.stack_id}-postgres-data`
    const rtVolName = `${stack.stack_id}-runtime`
    const pgVolInfo = JSON.parse(await engine("volume", "inspect", pgVolName))[0]
    const rtVolInfo = JSON.parse(await engine("volume", "inspect", rtVolName))[0]
    assert.match(stack.ids[pgVolName], /^[0-9a-f]{32}$/)
    assert.match(stack.ids[rtVolName], /^[0-9a-f]{32}$/)
    assert.notEqual(stack.ids[pgVolName], stack.ids[rtVolName])
    assert.equal(stack.ids[pgVolName], pgVolInfo.Labels["io.durfuel.dev-volume-id"])
    assert.equal(stack.ids[rtVolName], rtVolInfo.Labels["io.durfuel.dev-volume-id"])

    const statusText = await run(launcher, ["status", stack.state_dir])
    assert.equal(JSON.parse(statusText).container_state, "running")
    for (const secret of [
      login.password,
      (await readFile(join(stack.state_dir, "postgres-password"), "utf8")).trim(),
      (await readFile(join(stack.state_dir, "session-secret"), "utf8")).trim(),
      (await readFile(join(stack.state_dir, "csrf-secret"), "utf8")).trim(),
    ]) {
      assert.ok(!statusText.includes(secret), "Status output exposed a secret")
    }
    assert.ok(
      (await run(launcher, ["logs", stack.state_dir, "app"])).includes("application.started"),
    )
    assert.ok((await run(launcher, ["logs", stack.state_dir, "postgres"])).length > 0)
    assert.ok((await run(launcher, ["logs", stack.state_dir, "mailpit"])).length > 0)
  }

  // Restart A and confirm runtime volume persists APP_BASE_URL + secrets cleanly.
  phase = "restart-and-teardown-a"
  await engine("restart", appName(a))
  await healthy(a)
  await tearDownStack(a.state_dir)
  await assertGone(a)
  await healthy(b)
  console.log("Concurrent worktrees, demo seeding, secret hygiene, restart, and teardown: PASS")

  // Failure & SIGTERM cleanup + inspection fault refusal/retry.
  phase = "fault-injection"
  const tools = join(directory, "tools")
  await mkdir(tools)
  const binary = (await run("sh", ["-c", 'command -v "$1"', "runtime", runtime])).trim()
  await writeFile(
    join(tools, runtime),
    `#!/usr/bin/env bash
set -eu
if [[ \${DEV_STACK_TEST_FAULT:-} == image-inspect && " $* " == *' image inspect '* ]]; then
    count=0
    if [[ -f $DEV_STACK_TEST_GATE ]]; then read -r count < "$DEV_STACK_TEST_GATE"; fi
    count=$((count + 1))
    printf '%s\\n' "$count" > "$DEV_STACK_TEST_GATE"
    if ((count >= 3)); then echo 'Injected inspection failure' >&2; exit 42; fi
fi
if [[ \${DEV_STACK_TEST_FAULT:-} == stopped-inspect && " $* " == *' container inspect '* ]]; then
    echo 'Injected inspection failure' >&2
    exit 42
fi
if [[ ( \${DEV_STACK_TEST_FAULT:-} == fail || \${DEV_STACK_TEST_FAULT:-} == interrupt ) && " $* " == *' create '* && " $* " == *'-app '* ]]; then
    touch "$DEV_STACK_TEST_GATE"
    if [[ $DEV_STACK_TEST_FAULT == interrupt ]]; then sleep 60; fi
    exit 42
fi
exec "$DEV_STACK_TEST_ENGINE" "$@"
`,
    { mode: 0o700 },
  )

  for (const fault of ["fail", "interrupt"]) {
    phase = `${fault}:startup`
    const state = join(directory, fault)
    const gate = join(directory, `${fault}.gate`)
    trackStack(state)
    const task = start(launcher, ["up", state], {
      env: {
        ...env,
        DEV_STACK_IMAGE: baseImage,
        DEV_STACK_SEED: "0",
        PATH: `${tools}:${env.PATH}`,
        DEV_STACK_TEST_GATE: gate,
        DEV_STACK_TEST_FAULT: fault,
        DEV_STACK_TEST_ENGINE: binary,
      },
    })
    if (fault === "interrupt") {
      await waitFor(() => exists(gate), "Startup did not reach interruption gate")
      process.kill(-task.child.pid, "SIGTERM")
      // Send a second SIGTERM during rollback to verify startup_cleanup completes uninterrupted.
      await new Promise((resolveWait) => setTimeout(resolveWait, 200))
      try {
        process.kill(-task.child.pid, "SIGTERM")
      } catch {
        // Already exited.
      }
    }
    const result = await task.done
    await writeFile(`${state}.startup.log`, result.stderr, { mode: 0o600 })
    assert.notEqual(result.code, 0)
    await assertGone(await record(state))
    untrackStack(state)
    await healthy(b)
  }

  for (const fault of ["image-inspect", "stopped-inspect"]) {
    phase = `${fault}:cleanup`
    const state = join(directory, fault)
    const stack = await launch(state, worktrees[0], baseImage, { DEV_STACK_SEED: "0" })
    if (fault === "stopped-inspect") await engine("stop", "--time=20", appName(stack))
    const result = await start(launcher, ["down", state], {
      env: {
        ...env,
        PATH: `${tools}:${env.PATH}`,
        DEV_STACK_TEST_FAULT: fault,
        DEV_STACK_TEST_GATE: join(directory, `${fault}.counter`),
        DEV_STACK_TEST_ENGINE: binary,
      },
    }).done
    assert.notEqual(result.code, 0, "Inspection error must not confirm cleanup")
    assert.notEqual((await record(state)).status, "down")
    await healthy(b)
    await tearDownStack(state)
    await assertGone(stack)
  }
  console.log("Startup failure/interrupt cleanup and inspection-fault refusal/retry: PASS")

  // Ownership tampering, multi-document JSON, missing ID, and symlink rejection.
  phase = "ownership-rejection"
  assert.notEqual((await start(launcher, ["up", b.state_dir]).done).code, 0)
  const copied = join(directory, "copied")
  await mkdir(copied)
  await copyFile(join(b.state_dir, "connection.json"), join(copied, "connection.json"))
  assert.notEqual((await start(launcher, ["down", copied]).done).code, 0)

  const originalB = await readFile(join(b.state_dir, "connection.json"), "utf8")
  // Multi-document connection.json must be rejected.
  await writeFile(
    join(b.state_dir, "connection.json"),
    `${JSON.stringify({ resources: [{ kind: "rm", name: "evil" }] })}\n${originalB}`,
  )
  try {
    assert.notEqual(
      (await start(launcher, ["down", b.state_dir]).done).code,
      0,
      "Multi-document connection.json was accepted",
    )
  } finally {
    await writeFile(join(b.state_dir, "connection.json"), originalB)
  }

  // Altered run_id must be rejected.
  await writeFile(
    join(b.state_dir, "connection.json"),
    JSON.stringify({ ...JSON.parse(originalB), run_id: "0".repeat(32) }),
  )
  try {
    assert.notEqual((await start(launcher, ["down", b.state_dir]).done).code, 0)
  } finally {
    await writeFile(join(b.state_dir, "connection.json"), originalB)
  }

  // Altered resource ID must be rejected.
  const alteredB = JSON.parse(originalB)
  alteredB.ids[appName(b)] = "0".repeat(64)
  await writeFile(join(b.state_dir, "connection.json"), JSON.stringify(alteredB))
  try {
    assert.notEqual((await start(launcher, ["down", b.state_dir]).done).code, 0)
  } finally {
    await writeFile(join(b.state_dir, "connection.json"), originalB)
  }

  // Missing recorded ID for a surviving resource must fail closed on both down and status.
  const missingIdB = JSON.parse(originalB)
  delete missingIdB.ids[appName(b)]
  await writeFile(join(b.state_dir, "connection.json"), JSON.stringify(missingIdB))
  try {
    assert.notEqual(
      (await start(launcher, ["down", b.state_dir]).done).code,
      0,
      "Missing recorded resource ID failed open on down",
    )
    assert.notEqual(
      (await start(launcher, ["status", b.state_dir]).done).code,
      0,
      "Missing recorded resource ID failed open on status",
    )
  } finally {
    await writeFile(join(b.state_dir, "connection.json"), originalB)
  }

  // Symlinked state directory (including trailing /, /., and newline suffix) must never tear down another stack.
  const linkedToB = join(directory, "linked-to-b")
  const newlineLinkedToB = join(directory, "b\n")
  await symlink(b.state_dir, linkedToB)
  await symlink(b.state_dir, newlineLinkedToB)
  for (const candidate of [
    linkedToB,
    `${linkedToB}/`,
    `${linkedToB}/.`,
    newlineLinkedToB,
    `${newlineLinkedToB}/`,
    `${newlineLinkedToB}/.`,
  ]) {
    assert.notEqual(
      (await start(launcher, ["down", candidate]).done).code,
      0,
      `Symlinked state path was accepted: ${JSON.stringify(candidate)}`,
    )
  }
  await healthy(b)

  // Symlinked operation.lock and inspect-error.log must never clobber targets.
  const linkedState = join(directory, "linked-lock")
  const victim = join(directory, "victim.txt")
  await mkdir(linkedState)
  await writeFile(victim, "untouched")
  await copyFile(join(b.state_dir, "connection.json"), join(linkedState, "connection.json"))
  await symlink(victim, join(linkedState, "operation.lock"))
  assert.notEqual((await start(launcher, ["down", linkedState]).done).code, 0)
  assert.equal(await readFile(victim, "utf8"), "untouched")
  const inspectVictim = join(directory, "inspect-victim.txt")
  await writeFile(inspectVictim, "untouched-inspect")
  await symlink(inspectVictim, join(b.state_dir, "inspect-error.log"))
  try {
    await writeFile(
      join(b.state_dir, "connection.json"),
      JSON.stringify({ ...JSON.parse(originalB), run_id: "0".repeat(32) }),
    )
    assert.notEqual((await start(launcher, ["down", b.state_dir]).done).code, 0)
    assert.equal(await readFile(inspectVictim, "utf8"), "untouched-inspect")
  } finally {
    await unlink(join(b.state_dir, "inspect-error.log"))
    await writeFile(join(b.state_dir, "connection.json"), originalB)
  }

  // Option-shaped URLs in editable connection.json must never inject curl flags during seed.
  const evilCurlCfg = join(directory, "evil-curl.cfg")
  const evilOutput = join(directory, "evil-curl.out")
  await writeFile(evilCurlCfg, `output = "${evilOutput}"\n`)
  await writeFile(
    join(b.state_dir, "connection.json"),
    JSON.stringify({
      ...JSON.parse(originalB),
      url: `-K ${evilCurlCfg}`,
      mailpit_url: `-K ${evilCurlCfg}`,
    }),
  )
  try {
    const seedRes = await start(launcher, ["seed", b.state_dir], {
      env: { ...env, DEV_STACK_DEMO_EMAIL: "seedcheck@fueltracker.local" },
    }).done
    assert.equal(seedRes.code, 0, `Seed with live-binding derivation failed: ${seedRes.stderr}`)
    assert.equal(await exists(evilOutput), false, "Editable connection.json injected curl options")
  } finally {
    await writeFile(join(b.state_dir, "connection.json"), originalB)
  }
  await healthy(b)

  // T3 worktree wrapper and runOnSettle hook verification.
  phase = "worktree:settle"
  const t3Config = JSON.parse(await readFile(join(root, "t3.json"), "utf8"))
  const hooks = t3Config.scripts.filter((script) => script.runOnSettle)
  assert.equal(hooks.length, 1, "t3.json must declare exactly one runOnSettle script")

  const threadEnv = {
    ...env,
    DEV_STACK_IMAGE: baseImage,
    XDG_STATE_HOME: join(directory, "thread-state"),
    T3CODE_WORKTREE_PATH: worktrees[0],
  }
  const threadOptions = { cwd: worktrees[0], env: threadEnv }
  const siblingOptions = {
    cwd: worktrees[1],
    env: { ...threadEnv, T3CODE_WORKTREE_PATH: worktrees[1] },
  }
  const settle = (extraEnv = {}) =>
    start("bash", ["-c", hooks[0].command], {
      ...threadOptions,
      env: { ...threadEnv, ...extraEnv },
    })

  const registration = join(worktrees[0], ".local/dev-stack.json")
  const readRegistration = async () => JSON.parse(await readFile(registration, "utf8"))

  // Unused worktree settles cleanly.
  assert.equal((await settle().done).code, 0, "Unused worktree settlement failed")

  // Older worktree without scripts/dev_stack_thread.sh.
  const siblingRegistration = join(worktrees[1], ".local/dev-stack.json")
  const siblingWrapper = join(worktrees[1], "scripts/dev_stack_thread.sh")
  await rename(siblingWrapper, `${siblingWrapper}.held`)
  try {
    assert.equal((await start("bash", ["-c", hooks[0].command], siblingOptions).done).code, 0)
    await mkdir(dirname(siblingRegistration), { recursive: true, mode: 0o700 })
    await writeFile(siblingRegistration, "{}")
    assert.notEqual((await start("bash", ["-c", hooks[0].command], siblingOptions).done).code, 0)
    await unlink(siblingRegistration)
  } finally {
    await rename(`${siblingWrapper}.held`, siblingWrapper)
  }

  // Prerequisite failure cleans up registration.
  assert.notEqual(
    (
      await start("bash", [threadLauncher, "up"], {
        ...threadOptions,
        env: { ...threadEnv, DEV_STACK_RUNTIME: "unsupported" },
      }).done
    ).code,
    0,
  )
  await assert.rejects(readRegistration(), { code: "ENOENT" })

  // Mid-startup failure retains registration; settle cleans it up.
  const failedThread = await start("bash", [threadLauncher, "up"], {
    ...threadOptions,
    env: {
      ...threadEnv,
      DEV_STACK_SEED: "0",
      PATH: `${tools}:${env.PATH}`,
      DEV_STACK_TEST_FAULT: "fail",
      DEV_STACK_TEST_GATE: join(directory, "thread-fail.gate"),
      DEV_STACK_TEST_ENGINE: binary,
    },
  }).done
  assert.notEqual(failedThread.code, 0)
  const failedThreadStack = await record((await readRegistration()).state_dir)
  assert.equal(failedThreadStack.status, "down")
  assert.equal((await settle().done).code, 0)
  await assertGone(failedThreadStack)
  await assert.rejects(readRegistration(), { code: "ENOENT" })

  // Launch thread-owned demo stack with seeding enabled.
  const thread = JSON.parse(await run("bash", [threadLauncher, "up"], threadOptions))
  trackStack(thread.state_dir, worktrees[0])
  const originalRegistration = await readFile(registration, "utf8")
  assert.notEqual((await start("bash", [threadLauncher, "up"], threadOptions).done).code, 0)
  assert.equal(await readFile(registration, "utf8"), originalRegistration)

  // Standalone dev_stack.sh down (without matching worktree owner) must NOT tear down a thread-owned stack.
  assert.notEqual(
    (await start(launcher, ["down", thread.state_dir]).done).code,
    0,
    "Standalone down bypassed thread worktree ownership",
  )
  await healthy(thread)

  // Registration lock prevents concurrent settle.
  const lockGate = join(directory, "thread-lock.gate")
  const lock = start(
    "flock",
    [
      "--no-fork",
      `${registration}.lock`,
      "sh",
      "-c",
      'touch "$1"; exec sleep 60',
      "lock",
      lockGate,
    ],
    threadOptions,
  )
  await waitFor(() => exists(lockGate), "Registration lock was not acquired")
  try {
    assert.notEqual((await settle().done).code, 0, "Concurrent settle bypassed lock")
  } finally {
    process.kill(-lock.child.pid, "SIGTERM")
    await lock.done
  }

  await verifySeededDemoLogin(thread)
  assert.equal(
    JSON.parse(await run("bash", [threadLauncher, "status"], threadOptions)).container_state,
    "running",
  )
  assert.ok(
    (await run("bash", [threadLauncher, "logs"], threadOptions)).includes("application.started"),
  )

  // Copied registration and mismatched T3CODE_WORKTREE_PATH are rejected, and recovery preserves original owner.
  await mkdir(dirname(siblingRegistration), { recursive: true, mode: 0o700 })
  await copyFile(registration, siblingRegistration)
  await recoverPendingWorktreeRegistrations()
  assert.equal(
    liveStacks.get(thread.state_dir)?.ownerWorktree,
    worktrees[0],
    "Registration recovery overwrote stack owner from copied registration",
  )
  assert.notEqual(
    (await start("bash", ["-c", hooks[0].command], siblingOptions).done).code,
    0,
    "Copied registration authorized another worktree",
  )
  await unlink(siblingRegistration)
  assert.notEqual((await settle({ T3CODE_WORKTREE_PATH: worktrees[1] }).done).code, 0)

  // Tampered JSON cannot tear down another worktree's stack (enforced by container worktree label).
  const otherThread = JSON.parse(
    await run("bash", [threadLauncher, "up"], {
      ...siblingOptions,
      env: { ...siblingOptions.env, DEV_STACK_SEED: "0" },
    }),
  )
  trackStack(otherThread.state_dir, worktrees[1])
  const otherConnection = await readFile(join(otherThread.state_dir, "connection.json"), "utf8")
  await writeFile(
    registration,
    JSON.stringify({ ...(await readRegistration()), state_dir: otherThread.state_dir }),
  )
  await writeFile(
    join(otherThread.state_dir, "connection.json"),
    JSON.stringify({ ...JSON.parse(otherConnection), source_dir: worktrees[0] }),
  )
  try {
    assert.notEqual((await settle().done).code, 0, "Edited JSON bypassed worktree label")
  } finally {
    await writeFile(join(otherThread.state_dir, "connection.json"), otherConnection)
    await writeFile(registration, originalRegistration)
  }
  await healthy(otherThread)
  await healthy(thread)

  assert.equal((await start("bash", ["-c", hooks[0].command], siblingOptions).done).code, 0)
  untrackStack(otherThread.state_dir)
  await assertGone(otherThread)

  // Missing connection record retains registration.
  const missingConnection = await readFile(join(thread.state_dir, "connection.json"), "utf8")
  await unlink(join(thread.state_dir, "connection.json"))
  try {
    assert.notEqual((await settle().done).code, 0)
  } finally {
    await writeFile(join(thread.state_dir, "connection.json"), missingConnection)
  }

  // Inspection fault during settle retains registration; retry completes teardown cleanly.
  const refusedSettle = await settle({
    PATH: `${tools}:${env.PATH}`,
    DEV_STACK_TEST_FAULT: "image-inspect",
    DEV_STACK_TEST_GATE: join(directory, "thread-inspect.counter"),
    DEV_STACK_TEST_ENGINE: binary,
  }).done
  assert.notEqual(refusedSettle.code, 0)
  assert.equal(await readFile(registration, "utf8"), originalRegistration)
  assert.notEqual((await record(thread.state_dir)).status, "down")

  assert.equal((await settle().done).code, 0)
  untrackStack(thread.state_dir)
  await assertGone(thread)
  await assert.rejects(readRegistration(), { code: "ENOENT" })
  assert.equal((await settle().done).code, 0, "Repeated settlement failed")
  await healthy(b)
  console.log("T3 worktree settlement, ownership rejection, lock safety, and cleanup retry: PASS")

  // Clean up remaining stack B.
  phase = "final-cleanup"
  await tearDownStack(b.state_dir)
  await assertGone(b)
  console.log("All isolated demo stack checks: PASS")
} catch (error) {
  await writeFile(join(directory, "failure.txt"), String(error.stack), { mode: 0o600 })
  console.error(`Stack regression FAILED in phase ${phase}: ${error.message}`)
  console.error(`Private diagnostics: ${directory}/failure.txt`)
  process.exitCode = 1
} finally {
  await cleanupAll()
}
