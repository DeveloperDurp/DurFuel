-- +goose Up
CREATE TABLE personal_access_tokens (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash bytea NOT NULL UNIQUE,
    name text NOT NULL,
    expires_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

CREATE TABLE personal_access_token_scopes (
    token_id uuid NOT NULL REFERENCES personal_access_tokens(id) ON DELETE RESTRICT,
    scope text NOT NULL CHECK (scope IN ('fuel:read', 'fuel:write', 'vehicle:read', 'vehicle:write', 'profile:read')),
    PRIMARY KEY (token_id, scope)
);

CREATE TABLE idempotency_responses (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    idempotency_key text NOT NULL,
    request_hash bytea NOT NULL,
    status_code integer NOT NULL CHECK (status_code BETWEEN 100 AND 599),
    response_body jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    UNIQUE (user_id, idempotency_key)
);

CREATE TABLE import_batches (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    filename text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'processing', 'completed', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    completed_at timestamptz,
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0)
);

CREATE TABLE import_rows (
    id uuid PRIMARY KEY,
    batch_id uuid NOT NULL REFERENCES import_batches(id) ON DELETE RESTRICT,
    row_number integer NOT NULL CHECK (row_number > 0),
    raw_data jsonb NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'accepted', 'rejected')),
    error_detail text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (batch_id, row_number)
);

CREATE INDEX personal_access_tokens_user_active_idx ON personal_access_tokens (user_id, expires_at) WHERE revoked_at IS NULL;
CREATE INDEX import_batches_user_cursor_idx ON import_batches (user_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE import_rows;
DROP TABLE import_batches;
DROP TABLE idempotency_responses;
DROP TABLE personal_access_token_scopes;
DROP TABLE personal_access_tokens;
