-- name: CreateVehicle :one
INSERT INTO vehicles (id, user_id, name, mode) VALUES ($1, $2, $3, $4) RETURNING id, user_id, name, nickname, make, model, model_year, fuel_type, currency, distance_unit, volume_unit, economy_unit, timezone, mode, tracking_epoch_started_at, archived_at, created_at, updated_at, row_version;
-- name: GetVehicle :one
SELECT id, user_id, name, nickname, make, model, model_year, fuel_type, currency, distance_unit, volume_unit, economy_unit, timezone, mode, tracking_epoch_started_at, archived_at, created_at, updated_at, row_version FROM vehicles WHERE id = $1 AND user_id = $2;
-- name: ListVehicles :many
SELECT id, user_id, name, nickname, make, model, model_year, fuel_type, currency, distance_unit, volume_unit, economy_unit, timezone, mode, tracking_epoch_started_at, archived_at, created_at, updated_at, row_version FROM vehicles WHERE user_id = $1 ORDER BY updated_at DESC, id DESC LIMIT $2;
-- name: UpdateVehicle :execrows
UPDATE vehicles SET name = $3, archived_at = $4, row_version = row_version + 1, updated_at = now() WHERE id = $1 AND user_id = $2 AND row_version = $5;
