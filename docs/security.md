# Security

## Authentication and Authorization

Browser sessions are server-side records with a 30-day lifetime and CSRF protection. Password reset
responses do not reveal whether an email exists. Passwords are hashed with the configured auth
hasher. Email verification links expire after 24 hours; reset links expire after one hour.

API authentication uses one-time-revealed PATs with the `ft_pat_` prefix. Only SHA-256 token hashes
are persisted. PATs have explicit scopes: `vehicles:read`, `vehicles:write`, `fuel_entries:read`,
`fuel_entries:write`, `stats:read`, and `exports:read`. Revoke unused tokens and use the smallest
scope set. Never log or paste a PAT.

## HTTP Controls

API request bodies are capped at 1 MiB and requests receive a 10-second application timeout. Server
timeouts default to 5s header read, 15s read, 30s write, 60s idle, and 20s graceful shutdown.
The PostgreSQL-backed limiter allows 100 requests per principal/endpoint window per minute and emits
`RateLimit-Limit`, `RateLimit-Remaining`, and `RateLimit-Reset`. A `429` response is the client retry
signal; honor the reset value and use backoff.

Writes requiring `Idempotency-Key` retain an exact response for 24 hours, scoped to principal and
operation. Reusing a key with a different canonical JSON body is rejected; concurrent reuse is
reported as in flight. Conditional updates and deletes require a strong `If-Match` ETag.

## Data Handling

All queries are owner-scoped. API errors use sanitized RFC 9457 problem responses. Request logs
contain method, path, status, and request ID, not credentials or bodies. CSV import limits are 10 MiB
per file, 256 KiB per record, 64 KiB per field, and 100,000 data rows. Spreadsheet formula prefixes
are escaped on export and never evaluated.

## Account Erasure

There is no self-service erasure endpoint. An authorized operator must verify the request, export the
owner's data if required, delete the user and dependent records according to the retention policy,
and purge backups according to backup retention. Audit events may require a legally justified
retention exception. Record the ticket, operator, scope, and completion time without recording
passwords or token secrets.

## Alerts and Gaps

The deployment must alert on health readiness failures, repeated process restarts, database connection
failures, SMTP delivery failures, sustained 429s, backup age/checksum failure, and restore-drill
failure. The application exports Prometheus text metrics at `GET /metrics` (`internal/telemetry`) for
HTTP request counts, HTTP 5xx error counts, cumulative HTTP request duration, and PostgreSQL
connection pool counts; restrict `/metrics` access at the reverse proxy or network boundary because it
is unauthenticated. The application does not ship alert rules or export per-status 429, SMTP delivery,
or backup/restore metrics, so alert rules and remaining signal coverage still require metrics scraping
alongside proxy, database, log, or job monitoring. Threat modeling, dependency scanning
(`task security`), TLS policy, and secret rotation remain deployment responsibilities.
