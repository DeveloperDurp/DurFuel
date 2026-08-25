# Architecture

Fueltracker is a single Go HTTP process with PostgreSQL as its system of record. The process loads
environment configuration once, opens a `pgxpool`, wires store adapters and domain services, then
serves the API and server-rendered web UI. Frontend assets are generated into the embedded web
asset bundle by `bun run assets`.

## Boundaries

- `cmd/fueltracker` handles signals and starts the process.
- `internal/config` parses and validates URLs, secrets, durations, port, and log level.
- `internal/httpserver` owns HTTP timeouts, request IDs, recovery, health endpoints, and web routes.
- `internal/api/v1` adapts the generated OpenAPI server to account, vehicle, entry, statistics,
  exporter, PAT, idempotency, and rate-limit services.
- `internal/store` owns PostgreSQL access; generated SQL code is under `internal/store/gen`.
- `internal/domain`, `internal/fuelentry`, and `internal/statistics` own typed values and calculations.
- `internal/csvio`, `internal/importer`, and `internal/exporter` implement portable data exchange.

All records are owner-scoped. PostgreSQL foreign keys and service lookups enforce that a user cannot
read or mutate another user's vehicle, entry, session, token, or import batch.

## Data Flow

HTTP input is parsed at the generated OpenAPI or CSV boundary, mapped to typed domain values, and
then persisted in PostgreSQL transactions. Derived economy values are recomputed from ordered
authoritative entries after edits or deletes. SMTP is an outbound dependency for verification and
password-reset mail; no mail contents are logged.

## Routes

`GET /health/live` is process liveness. `GET /health/ready` checks PostgreSQL readiness. `/api/v1/`
is the generated API subtree. Web account, vehicle, session, token, CSV, statistics, and API-doc
routes are mounted below `/`; see [api.md](api.md) for the public API and web route inventory.

## Operational Gaps

The repository includes a container image definition, Compose baseline, forward-only migration
command, and Prometheus metrics endpoint. It does not include reverse-proxy configuration, a backup
scheduler, alert rule set, hosted deployment, or paging policy. An operator must supply these and
record ownership before production use.
