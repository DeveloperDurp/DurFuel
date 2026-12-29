# API

`api/openapi.yaml` is normative and is served at `GET /docs/api/openapi.yaml` and
`GET /api/openapi.yaml`; the HTML documentation is at `/docs/api` and `/api-docs`. The served contract
has a SHA-256 strong ETag and a five-minute public cache. Fetching the YAML with a matching
`If-None-Match` from the HTML document endpoint returns `304`.

## Authentication

Send `Authorization: Bearer ft_pat_<secret>`. The PAT secret is displayed once after creation at
`POST /api/v1/tokens` or the browser token page. The create response never returns it again. All API
writes that create resources require `Idempotency-Key` (1-255 characters). Updates and deletes
require `If-Match` with the current strong ETag.

## Routes

| Method | Route | Scope |
| --- | --- | --- |
| GET | `/api/v1/me` | `vehicles:read` |
| POST | `/api/v1/tokens` | `vehicles:write` |
| GET, POST | `/api/v1/vehicles` | `vehicles:read`, `vehicles:write` |
| GET, PATCH | `/api/v1/vehicles/{id}` | `vehicles:read`, `vehicles:write` |
| GET, POST | `/api/v1/vehicles/{id}/fuel-entries` | `fuel_entries:read`, `fuel_entries:write` |
| GET, PATCH, DELETE | `/api/v1/fuel-entries/{id}` | `fuel_entries:read`, `fuel_entries:write` |
| GET | `/api/v1/statistics` | `stats:read` |
| GET | `/api/v1/statistics/chart-series` | `stats:read` |
| GET | `/api/v1/exports/fuel-entries.csv` | `exports:read` |

List routes use opaque `cursor` values and `limit` 1-100, default 50. `from` and `to` are inclusive
`YYYY-MM-DD` dates. Decimal values are strings; API volume units are `gallon_us` or `liter`, and
API currencies are USD, EUR, GBP, CAD, or AUD. Errors are `application/problem+json`; `401`, `404`,
`409`, `412`, `422`, and `429` have stable problem categories described by the contract.

Pagination cursors identify a position within the authenticated owner’s results. Restart from the
first page if an old or malformed cursor returns `400`. Statistics and CSV exports require exactly
one active vehicle and return `400` otherwise. Statistics report spend in the vehicle’s currency
only, without currency conversion. The statistics summary returns `400` if the vehicle uses a
currency outside the API list. Fuel entries cannot be voided by PATCH. Unsupported status
changes return `422`. Requests that exceed the body limit return `413`.

## curl Smoke Examples

```sh
BASE_URL=http://127.0.0.1:8080
curl --fail "$BASE_URL/health/live"
curl --fail "$BASE_URL/api/openapi.yaml" -o /tmp/fueltracker-openapi.yaml
test "$(curl --silent --output /dev/null --write-out '%{http_code}' "$BASE_URL/api/v1/me")" = 401
test "$(curl --silent --output /dev/null --write-out '%{http_code}' "$BASE_URL/api/v1/exports/fuel-entries.csv")" = 401
```

These examples are fixture-safe: they exercise liveness, contract delivery, and the unauthenticated
boundary without inventing an account or token. Authenticated requests require a verified account and
a PAT created once at `/tokens`; do not put secrets directly in a shell command saved to history.
