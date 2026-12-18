# Deployment

The release unit is the immutable `fueltracker` image. Build it with `task container`; release
builds should pass `VERSION`, `COMMIT`, and `BUILD_DATE` as Docker build arguments. The image
contains no secrets and runs as UID 65532 with a read-only root filesystem.

Deploy in this order:

1. Build and scan the image, then publish it under an immutable digest.
2. Run `/usr/local/bin/fueltracker migrate` once with the release image and the production
   `DATABASE_URL`. This command is forward-only and takes a PostgreSQL advisory lock.
3. Roll out the new binary/image after the migration exits successfully.
4. Verify `/health/live`, `/health/ready`, `/metrics`, logs, and the build fields in startup logs.

The application never migrates at startup. Do not run `down`, `reset`, or destructive migration
commands during a rollout. Roll back application code by deploying the prior image only when its
queries remain compatible with the already-applied schema; otherwise roll forward with a compatible
migration.

Build and run the checked-in local baseline explicitly:

```sh
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export SESSION_SECRET="$(openssl rand -base64 32)"
export CSRF_SECRET="$(openssl rand -base64 32)"
docker build --tag fueltracker:local .
docker compose up -d --wait
curl --fail http://127.0.0.1:8080/health/live
curl --fail http://127.0.0.1:8080/health/ready
docker compose down --volumes
```

Compose runs PostgreSQL, Mailpit, the one-shot migration job, and the app. Set secrets through the
environment or a protected `--env-file`; never put them in this repository. `task container` builds
the image with the repository's version metadata arguments, and `task smoke` runs the Compose health,
metrics, backup, restart, migration-version, and restore checks. Both require Docker Compose.

For isolated per-thread demo stacks with automatic T3 Code settle teardown, see
[development.md](development.md).
