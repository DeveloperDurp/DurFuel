-- +goose Up
-- The composite vehicle/owner FK covers the same non-null vehicle_id.
ALTER TABLE fuel_entries DROP CONSTRAINT fuel_entries_vehicle_id_fkey;
-- The unique constraint already indexes the rate window key.
DROP INDEX auth_rate_limit_windows_subject_idx;
DROP INDEX verification_tokens_user_purpose_idx;
DROP INDEX personal_access_tokens_user_active_idx;
DROP INDEX import_batches_user_cursor_idx;
DROP INDEX audit_events_user_cursor_idx;
DROP INDEX audit_events_entity_idx;

-- +goose Down
ALTER TABLE fuel_entries ADD CONSTRAINT fuel_entries_vehicle_id_fkey
    FOREIGN KEY (vehicle_id) REFERENCES vehicles(id) ON DELETE RESTRICT;
CREATE INDEX auth_rate_limit_windows_subject_idx ON auth_rate_limit_windows (subject_key, window_started_at DESC);
CREATE INDEX verification_tokens_user_purpose_idx ON verification_tokens (user_id, purpose, expires_at);
CREATE INDEX personal_access_tokens_user_active_idx ON personal_access_tokens (user_id, expires_at) WHERE revoked_at IS NULL;
CREATE INDEX import_batches_user_cursor_idx ON import_batches (user_id, created_at DESC, id DESC);
CREATE INDEX audit_events_user_cursor_idx ON audit_events (user_id, occurred_at DESC, id DESC);
CREATE INDEX audit_events_entity_idx ON audit_events (entity_type, entity_id, occurred_at DESC, id DESC);
