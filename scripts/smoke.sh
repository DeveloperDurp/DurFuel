#!/usr/bin/env bash
set -euo pipefail
umask 077

# Never operate on the default Compose project's data or use its credentials.
project="fueltracker-smoke-$(openssl rand -hex 12)"
port=${FUELTRACKER_PORT:-8080}
[[ $port =~ ^[0-9]+$ ]] || { echo 'Expected a numeric FUELTRACKER_PORT' >&2; exit 1; }
export FUELTRACKER_PORT=127.0.0.1:$port
export POSTGRES_PASSWORD APP_BASE_URL
POSTGRES_PASSWORD=$(openssl rand -hex 24)
APP_BASE_URL=${APP_BASE_URL:-https://smoke.example.test:8443}
host=${APP_BASE_URL#*://}
host=${host%%[/?#]*}
compose() { docker compose -f compose.yaml -p "$project" --env-file /dev/null "$@"; }
db() { compose exec -T postgres psql -v ON_ERROR_STOP=1 -U fueltracker -d fueltracker "$@"; }
backup=$(mktemp)
trap 'rm -f -- "$backup"; compose down -v --remove-orphans' EXIT

compose up -d --wait
url=http://127.0.0.1:$port
curl --noproxy '*' -fsS -H "Host: ${host##*@}" "$url/health/ready"
curl --noproxy '*' -fsS -H "Host: ${host##*@}" "$url/metrics" | grep 'fueltracker_db_pool_total_connections'
compose exec -T app /usr/local/bin/healthcheck live
compose exec -T postgres pg_dump -U fueltracker -d fueltracker >"$backup"
compose restart app
compose up -d --wait app
versions=$(db -Atc 'select count(*) from goose_db_version')
((versions > 0))

# Recreate the container before the restore drill to prove the named volume holds the data.
compose down
compose up -d --wait postgres
[[ $(db -Atc 'select count(*) from goose_db_version') == "$versions" ]]
compose down -v
compose up -d --wait postgres
db <"$backup"
[[ $(db -Atc 'select count(*) from goose_db_version') == "$versions" ]]
