# Backup And Restore

PostgreSQL is authoritative. A logical backup is suitable for the local drill. For deterministic
proof, checksum a canonical data-only dump: remove comments, session `SET` statements, and sequence
metadata while preserving column INSERT statements. Source and restored canonical dumps must have
the same SHA-256.

```sh
docker compose exec -T postgres pg_dump -U fueltracker -d fueltracker > backup.sql
cat backup.sql | docker compose exec -T postgres psql -U fueltracker -d fueltracker
```

Canonical checksum and restore evidence:

```sh
canonical_dump() {
  pg_dump --data-only --column-inserts --no-owner --no-privileges --no-comments \
    --no-publications --no-subscriptions "$1" |
    sed -E '/^(SET|SELECT pg_catalog.set_config|--|\\restrict|\\unrestrict)/d;/^SELECT pg_catalog.setval/d' |
    tr -d '\r'
}

canonical_dump "$SOURCE_DATABASE_URL" > source.canonical.sql
sha256sum source.canonical.sql
pg_dump --format=plain --no-owner --no-privileges "$SOURCE_DATABASE_URL" > backup.sql
createdb "$RESTORE_DATABASE"
psql "$RESTORE_DATABASE" < backup.sql
canonical_dump "$RESTORE_DATABASE" > restored.canonical.sql
sha256sum restored.canonical.sql
cmp source.canonical.sql restored.canonical.sql
sha256sum source.canonical.sql restored.canonical.sql
psql "$RESTORE_DATABASE" -Atc 'select count(*) from goose_db_version;'
psql "$RESTORE_DATABASE" -Atc "select count(*) from pg_catalog.pg_tables where schemaname = 'public';"
```

The evidence artifact must show matching SHA-256 values, a successful `cmp`, the Goose version, and
the public-table count. Raw `pg_dump` files are not compared because dump headers, session settings,
sequence values, and restore-time metadata are intentionally non-deterministic.

Production operators should use encrypted, immutable storage for scheduled `pg_basebackup` or a
managed PostgreSQL provider with WAL archiving and point-in-time recovery. For a dump artifact, write
and verify a checksum, for example `sha256sum backup.sql > backup.sql.sha256` followed by
`sha256sum --check backup.sql.sha256`. Define RPO as the maximum accepted WAL gap and RTO as the time
to provision a database, restore the base backup, replay WAL, run the forward migration command, and
pass readiness. The interim service targets are RPO 24 hours and RTO 4 hours; record actual values
per environment.

A restore drill must use a fresh database, restore the backup, compare representative row counts and
the Goose version, then start the prior or current image and check readiness. Keep the backup and
restore transcript in restricted operator storage. Do not restore production data into an
uncontrolled developer environment.

Backups include all PostgreSQL application tables: accounts, sessions, verification tokens, PATs and
scopes, vehicles, entries, epochs, imports, idempotency responses, rate windows, and audit events.
They exclude `.env` and other secrets, source control, image/build artifacts, proxy/TLS state, and
SMTP mailboxes. If a migration fails, stop the rollout, preserve the database state, inspect the migration error,
and repair with a new forward migration. Never auto-run destructive down migrations. For suspected
corruption, restore to a new database first, validate counts and application reads, then perform a
controlled cutover.
