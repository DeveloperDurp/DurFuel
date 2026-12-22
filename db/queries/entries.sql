-- name: CreateEntry :one
INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency, notes) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input::text,distance_unit,volume::text,volume_unit,unit_price::text,currency,notes,created_at,updated_at,row_version;
-- name: GetEntry :one
SELECT id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input::text,distance_unit,volume::text,volume_unit,unit_price::text,currency,notes,created_at,updated_at,row_version FROM fuel_entries WHERE id = $1 AND user_id = $2;
-- name: ListEntries :many
SELECT id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input::text,distance_unit,volume::text,volume_unit,unit_price::text,currency,notes,created_at,updated_at,row_version FROM fuel_entries WHERE user_id = $1 AND vehicle_id = $2 AND ($3::timestamptz = '0001-01-01 00:00:00+00'::timestamptz OR (occurred_at,id) < ($3,$4::uuid)) ORDER BY occurred_at DESC,id DESC LIMIT $5;
-- name: ListEntriesByTag :many
SELECT fe.id,fe.user_id,fe.vehicle_id,fe.occurred_at,fe.fill_status,fe.vehicle_mode,fe.distance_input::text,fe.distance_unit,fe.volume::text,fe.volume_unit,fe.unit_price::text,fe.currency,fe.notes,fe.created_at,fe.updated_at,fe.row_version FROM fuel_entries AS fe WHERE fe.user_id = $1 AND fe.vehicle_id = $2 AND ($3::timestamptz = '0001-01-01 00:00:00+00'::timestamptz OR (fe.occurred_at,fe.id) < ($3,$4::uuid)) AND EXISTS (SELECT 1 FROM fuel_entry_tags AS fet JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = fe.user_id WHERE fet.fuel_entry_id = fe.id AND lower(t.name) = lower($5::text)) ORDER BY fe.occurred_at DESC,fe.id DESC LIMIT $6;
-- name: UpdateEntry :execrows
UPDATE fuel_entries SET occurred_at=$4, notes=$5, row_version=row_version+1, updated_at=now() WHERE id=$1 AND user_id=$2 AND vehicle_id=$3 AND row_version=$6;
-- name: DeleteEntry :execrows
DELETE FROM fuel_entries WHERE id=$1 AND user_id=$2 AND vehicle_id=$3 AND row_version=$4;
-- name: ListStatsInputs :many
WITH previous AS (
    SELECT id, epoch_id, occurred_at, fill_status, vehicle_mode, COALESCE(distance_input::text, '') AS distance_input, distance_unit, COALESCE(volume::text, '') AS volume, volume_unit, COALESCE(unit_price::text, '') AS unit_price, currency
    FROM fuel_entries AS e
    WHERE e.user_id=$1 AND e.vehicle_id=$2 AND e.occurred_at < $3
    ORDER BY e.occurred_at DESC, e.id DESC
    LIMIT 1000
), ranged AS (
    SELECT id, epoch_id, occurred_at, fill_status, vehicle_mode, COALESCE(distance_input::text, '') AS distance_input, distance_unit, COALESCE(volume::text, '') AS volume, volume_unit, COALESCE(unit_price::text, '') AS unit_price, currency
    FROM fuel_entries AS e
    WHERE e.user_id=$1 AND e.vehicle_id=$2 AND e.occurred_at >= $3 AND e.occurred_at < $4
)
SELECT * FROM previous
UNION ALL
SELECT * FROM ranged
ORDER BY occurred_at ASC, id ASC;
