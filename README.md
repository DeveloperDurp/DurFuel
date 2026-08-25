# Fueltracker

Fueltracker is a private, multi-user liquid-fuel tracking application backed by PostgreSQL.

## Current Scope

The repository contains the Go HTTP service, embedded web assets, PostgreSQL schema and ordered
Goose migrations, OpenAPI 3.1 contract, scoped PAT API, web CSV import/export, and calculation
domain. The repository also includes `Dockerfile` and `compose.yaml`; it does not include a hosted
service or automated backup job. Those are operational responsibilities of the deployment owner.

## Requirements

- Go 1.26.0 or compatible Go 1.26 toolchain
- Bun 1.4.0 (the package manager declaration; frontend type definitions are 1.3.10)
- Task 3.x
- PostgreSQL compatible with the configured `pgx` client

## Local Setup

```sh
git clone <repository-url> fueltracker
cd fueltracker
cp .env.example .env
go mod download
bun install --frozen-lockfile
createdb fueltracker
go build -o fueltracker ./cmd/fueltracker
./fueltracker migrate
task verify
./fueltracker
```

Set the variables in `.env` in the shell before running the service. Generate both application
secrets with `openssl rand -base64 32`; never deploy the example values. The first account is
created at `/signup` and must verify its email through the configured SMTP server.

## Verification

```sh
task fmt-check
task lint
task unit
task api-test
task build
task verify
bun run test
```

`task container`, `task smoke`, `task integration`, and `task e2e` are executable validation tasks.
The Compose-based tasks require Docker Compose and the integration task requires its PostgreSQL
fixture. This checkout has no Git commits or remote, so fresh-clone validation is unavailable; the
local setup above is the honest working-tree procedure.

## Documentation

- [Architecture](docs/architecture.md)
- [Configuration](docs/configuration.md)
- [Deployment](docs/deployment.md)
- [Backup and restore](docs/backup-restore.md)
- [Security](docs/security.md)
- [API](docs/api.md)
- [CSV format](docs/csv-format.md)
- [Domain calculations](docs/domain-calculations.md)
- [Operations runbook](docs/runbook.md)

## License and Visibility

This repository is private and unlicensed. No permission to copy, distribute, modify, or use the
project is granted until the owner selects a license.
