# Development and Isolated Demo Stacks

Durfuel supports isolated, per-thread demo stacks so multiple worktrees or T3 Code threads can run
independent app instances against the same local Docker or rootless Podman daemon without port,
database, secret, or teardown collisions.

## Isolated demo stacks

Use `scripts/dev_stack.sh` directly when managing a named state directory outside the worktree:

```bash
bash scripts/dev_stack.sh up "$HOME/.local/state/durfuel/stack-a"
bash scripts/dev_stack.sh status "$HOME/.local/state/durfuel/stack-a"
bash scripts/dev_stack.sh logs "$HOME/.local/state/durfuel/stack-a" app
bash scripts/dev_stack.sh logs "$HOME/.local/state/durfuel/stack-a" postgres
bash scripts/dev_stack.sh logs "$HOME/.local/state/durfuel/stack-a" mailpit
bash scripts/dev_stack.sh down "$HOME/.local/state/durfuel/stack-a"
```

Each `up` builds a private image tag from the source worktree (or layers ownership labels onto
`DEV_STACK_IMAGE` when provided) and creates:

- An isolated bridge network (`durfuel-dev-<id>`)
- An isolated PostgreSQL 18 container and data volume (not published on the host)
- An isolated Mailpit container with a loopback-only web UI/API (`127.0.0.1:<port>`)
- A one-shot migration run (`fueltracker migrate`)
- A hardened, read-only `fueltracker serve` container bound to `127.0.0.1:<port>` with
  `APP_BASE_URL=http://localhost:<port>` (matching T3 Code preview and local port forwarding) and
  generated per-stack secrets stored in a private runtime volume and under the private state
  directory

By default (`DEV_STACK_SEED=1`), `up` registers and verifies a demo user through Mailpit and seeds
two sample vehicles with recent fill-up history so the dashboard, vehicle pages, fuel history,
statistics charts, and CSV export are immediately populated. Set `DEV_STACK_SEED=0` to start an
empty stack.

Read `connection.json` in the state directory for `url`, `port`, `mailpit_url`, `stack_id`,
`demo_login_file`, and resource IDs. `connection.json` and `status` output never contain passwords
or secrets; generated demo credentials are stored privately (`0600`) in `demo-login.json` inside
the state directory. When sharing running demo endpoints in chat, present every URL as a clickable
Markdown link (never plain or backticked text).

Runtime selection defaults to a local Unix socket:

1. `DOCKER_HOST=unix://...` when present and `docker` is installed (such as T3 Code workspaces)
2. Rootless `podman` socket (`${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock`)
3. Local Docker socket (`/var/run/docker.sock`)

Override with `DEV_STACK_RUNTIME=docker|podman` and `DEV_STACK_SOCKET=/abs/path/to.sock`. Remote
engine endpoints are refused.

`down` verifies ownership labels and recorded immutable resource IDs on every surviving resource
before removing containers, volumes, the stack network, and the private image tag. Diagnostic logs
and `connection.json` (updated to `status: "down"`) stay in the state directory.

## Thread-owned demo stacks and automatic T3 teardown

Import the project scripts from `t3.json` into T3 Code (or keep the T3 project scripts synced with
`t3.json`). In a thread with its own worktree, start or inspect the thread's demo stack with:

```bash
bash scripts/dev_stack_thread.sh up
bash scripts/dev_stack_thread.sh status
bash scripts/dev_stack_thread.sh logs app
bash scripts/dev_stack_thread.sh logs mailpit
bash scripts/dev_stack_thread.sh down
```

(Or `task dev-stack-thread` / `task dev-stack-thread ACTION=status|logs|down|settle` when `task` is
installed.)

The thread wrapper registers one stack per worktree in the gitignored `.local/dev-stack.json` file
and keeps stack state outside the checkout under
`${XDG_STATE_HOME:-$HOME/.local/state}/durfuel/worktree-stacks/`. An existing registration prevents
a second stack from overwriting the first.

The `t3.json` cleanup script has `runOnSettle: true`. When T3 Code settles a thread with its own
worktree, it runs `bash scripts/dev_stack_thread.sh settle` in that worktree, which verifies the
registration, `connection.json`, and resource worktree labels before tearing down the stack and
removing `.local/dev-stack.json`.

- Completing an agent turn does not trigger `settle`; the demo stays up during manual review.
- Repeated `settle` calls succeed cleanly when no stack is registered.
- If teardown fails (for example, while the container engine is unavailable), `.local/dev-stack.json`
  is retained so retrying `bash scripts/dev_stack_thread.sh settle` completes cleanup.
- Older worktrees without `scripts/dev_stack_thread.sh` succeed on `settle` as long as no
  `.local/dev-stack.json` registration exists.

## Regression test

Run the two-worktree isolation, demo seeding, ownership-rejection, and T3 `runOnSettle` test suite:

```bash
node scripts/dev_stack_test.mjs
```
