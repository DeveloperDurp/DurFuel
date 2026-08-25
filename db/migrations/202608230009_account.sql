-- +goose Up
ALTER TABLE users ADD COLUMN verified_at timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN verified_at;
