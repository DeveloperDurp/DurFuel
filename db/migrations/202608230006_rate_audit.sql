-- +goose Up
CREATE TABLE auth_rate_limit_windows (
    id uuid PRIMARY KEY,
    subject_key text NOT NULL,
    window_started_at timestamptz NOT NULL,
    request_count integer NOT NULL DEFAULT 0 CHECK (request_count >= 0),
    blocked_until timestamptz,
    UNIQUE (subject_key, window_started_at)
);

CREATE TABLE audit_events (
    id uuid PRIMARY KEY,
    user_id uuid REFERENCES users(id) ON DELETE RESTRICT,
    action text NOT NULL,
    entity_type text NOT NULL,
    entity_id uuid,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    request_id uuid,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX auth_rate_limit_windows_subject_idx ON auth_rate_limit_windows (subject_key, window_started_at DESC);
CREATE INDEX audit_events_user_cursor_idx ON audit_events (user_id, occurred_at DESC, id DESC);
CREATE INDEX audit_events_entity_idx ON audit_events (entity_type, entity_id, occurred_at DESC, id DESC);

-- +goose Down
DROP TABLE audit_events;
DROP TABLE auth_rate_limit_windows;
