-- name: GetVehicle :one
SELECT id, user_id, name, mode, tracking_epoch_started_at, archived_at, created_at, updated_at, row_version FROM vehicles WHERE id = $1 AND user_id = $2;
