# Versioned CSV Format

Fueltracker CSV is a portable, versioned interchange format for fuel records. The file is UTF-8
encoded and may begin with a UTF-8 BOM. Records are streamed in file order; the parser does not
sort or convert authoritative values. Import callers should write parsed records to a transaction
and roll that transaction back if any row fails.

## Schema

The first row is this exact header, in this exact order:

```text
schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes
```

`schema_version` is the literal `1`. Unknown versions and missing, reordered, or unknown headers
are rejected. CSV quoting follows RFC 4180 as implemented by Go's `encoding/csv`; CRLF and quoted
multiline fields are valid.

| Column | Required | Representation |
| --- | --- | --- |
| `vehicle_id` | yes | Non-empty domain vehicle identifier |
| `vehicle_name` | yes | UTF-8 text |
| `occurrence_time` | yes | RFC 3339 timestamp with an explicit numeric offset |
| `local_date` | yes | Exact `YYYY-MM-DD`; must match the timestamp's local date |
| `offset_minutes` | yes | Signed decimal integer; must match `occurrence_time` |
| `tracking_mode` | yes | `distance`, `odometer`, or `none` |
| `distance` | mode-dependent | Non-negative exact decimal, at most 6 fractional digits |
| `distance_unit` | with distance | `km` or `mi` |
| `odometer` | mode-dependent | Non-negative exact decimal, at most 6 fractional digits |
| `odometer_unit` | with odometer | `km` or `mi` |
| `volume` | yes except `missed` | Non-negative exact decimal, at most 6 fractional digits |
| `volume_unit` | with volume | `l`, `gal_us`, or `gal_imp` |
| `total_price` | no | Exact decimal in `currency` |
| `unit_price` | no | Exact decimal in `currency` |
| `currency` | yes | One of the domain's supported ISO 4217 codes |
| `fill_status` | yes | `full`, `partial`, or `missed` |
| `fuel_type` | no | UTF-8 text |
| `station` | no | UTF-8 text |
| `city_percentage` | no | Exact non-negative decimal, at most 6 fractional digits |
| `tags` | no | Pipe-separated UTF-8 tags; `|` is not allowed inside a tag |
| `notes` | no | UTF-8 text; quoted newlines are preserved |

Blank optional values remain absent. A `distance` record must provide `distance` and
`distance_unit`; an `odometer` record must provide `odometer` and `odometer_unit`. A `none` record leaves all four measurement columns blank.
CSV `distance` maps to a stored trip distance. Units are never
guessed: `gal`, `gallon`, `gallons`, and any other ambiguous token are rejected. `gal_us` and
`gal_imp` are distinct source units and are retained on export. Decimal and time parsing is strict;
scientific notation, fractions, malformed dates, and over-precision decimals are rejected.

The field names describe the calculation contracts in `docs/domain-calculations.md`: source
distance, odometer, volume, price, currency, status, and occurrence values remain authoritative.
Presentation rounding or cross-currency conversion is outside this format.

## Safety and Limits

The standard Go implementation uses these default hard limits: 10 MiB per file, 256 KiB per CSV
record, 64 KiB per field, and 100,000 data rows. Limits are configurable only downward or to an
explicit deployment policy. Input beyond a limit is rejected; it is never silently truncated.
Malformed CSV, invalid UTF-8, and all mapping failures are typed errors carrying the one-based CSV
row number and field where available. The parser invokes its sink only after a complete row has
passed mapping. A sink error stops the stream.

Exported text cells beginning with `=`, `+`, `-`, `@`, or `'` receive a leading apostrophe so
spreadsheet applications cannot interpret them as formulas. The parser removes that transport
escape only from text cells when the next character is one of those five prefixes. The exporter
doubles a literal leading apostrophe so ordinary round trips preserve text. Fueltracker
never evaluates formulas.

## Duplicate Advisories

Each parsed row receives a deterministic SHA-256 advisory fingerprint derived from its vehicle,
occurrence, status, volume, and station. A repeated fingerprint produces an advisory, not a parse
failure. Advisory order follows source row order. Consumers decide whether a duplicate is safe to
import; the parser never silently discards it.

The browser workflow is owner-scoped: `GET /csv/template` downloads the canonical header,
`/vehicles/{id}/data` previews a multipart upload, and `/imports/{batch}/confirm` commits a still
current preview. Preview batches expire after 30 minutes. `/imports/{batch}/errors.csv` downloads
row diagnostics. The API export is `GET /api/v1/exports/fuel-entries.csv`; the browser vehicle
export is `GET /vehicles/{id}/export?from=YYYY-MM-DD&until=YYYY-MM-DD`. Both emit UTF-8 CSV.

## Ordering and Round Trips

Export preserves input record order and always emits the canonical header. Re-exporting the same
typed records produces byte-identical CSV. The exporter emits original domain values and units,
rather than normalized display values. A successful export followed by parse therefore compares
authoritative typed values, not merely formatted strings.
