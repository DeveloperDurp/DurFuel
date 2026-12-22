# Durfuel

Durfuel (`fueltracker`) is a single-process Go and PostgreSQL multi-user fuel economy and vehicle
tracking application. It serves a server-rendered web UI (enhanced with HTMX, Alpine.js, and
Chart.js), a scoped personal-access-token OpenAPI v1 API, portable CSV import/export, and
Prometheus metrics.

## Local Development

### Isolated Demo Stack

Start an isolated local stack (PostgreSQL, Mailpit, one-shot migrations, seeded demo data, and the
hardened app container) for the current worktree:

```bash
bash scripts/dev_stack_thread.sh up
bash scripts/dev_stack_thread.sh status
bash scripts/dev_stack_thread.sh logs app
bash scripts/dev_stack_thread.sh down
```

For standalone named state directories or container runtime overrides, see
[docs/development.md](docs/development.md).

### Docker Compose Baseline

To run the checked-in Compose stack directly (see [docs/deployment.md](docs/deployment.md) for
required environment variables and rollout steps):

```bash
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export SESSION_SECRET="$(openssl rand -base64 32)"
export CSRF_SECRET="$(openssl rand -base64 32)"
docker build --tag fueltracker:local .
docker compose up -d --wait
```

## Verification and Testing

Install JavaScript dependencies with Bun (`bun install --frozen-lockfile`) and use
[Task](https://taskfile.dev/) to run the full repository verification gate:

```bash
task verify
```

Focused checks defined in `Taskfile.yml`:

- `task fmt-check` — verify Go (`gofumpt`, `goimports`) and Biome formatting without modifying files
- `task lint` — run `golangci-lint`, `nilaway`, `go vet`, Biome lint, and TypeScript typechecking
- `task unit` — run Go unit tests (`-race`) and `bun run test`
- `task integration` — run PostgreSQL integration tests
- `task api-test` — run API and contract tests
- `task e2e` — build frontend assets and run the consolidated Playwright E2E suite (`chromium`,
  `chromium-reduced-motion`, `chromium-forced-colors`, and `showcase`)
- `task security` — run `govulncheck`
- `task smoke` — smoke-test the Compose deployment, `/health/ready`, `/metrics`, backup, and restore

## Documentation

- [Development and Isolated Demo Stacks](docs/development.md)
- [Architecture](docs/architecture.md)
- [API Reference](docs/api.md)
- [Deployment](docs/deployment.md)
- [Configuration](docs/configuration.md)
- [Domain Calculations](docs/domain-calculations.md)
- [CSV Format](docs/csv-format.md)
- [Security](docs/security.md)
- [Threat Model](docs/threat-model.md)
- [Operations Runbook](docs/runbook.md)
- [Backup and Restore](docs/backup-restore.md)
