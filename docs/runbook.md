# Operations Runbook

## Signals

- Liveness is process-only: `GET /health/live`.
- Readiness requires a reachable database and returns 503 while the process drains.
- Metrics are Prometheus text at `GET /metrics`; route labels use mux patterns, never user paths.
- JSON logs include request IDs, bounded route names, status, duration, and optional W3C trace IDs.
  Credentials, query strings, tokens, and database URLs are not logged.

## Failure handling

An unavailable database keeps readiness false and prevents normal startup because the pool ping is
required. A bad secret or URL fails configuration parsing without printing its value. Send SIGTERM
to drain: readiness fails immediately, new work is rejected by the load balancer, and existing
requests get the configured shutdown window.

For concurrent release jobs, only one migration process proceeds because PostgreSQL advisory locks
serialize them. The application itself has no migration startup hook.

## Recovery checklist

1. Capture image digest, build metadata, logs, metrics, and the database migration version.
2. Stop rollout and preserve the database; do not issue `down` or `reset`.
3. Restore a backup/PITR target into a fresh database and run the restore drill checks.
4. Deploy a compatible prior image or a forward fix, then verify readiness and key API paths.
5. Record actual RPO/RTO and the incident evidence.
