-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY,
    email text NOT NULL,
    password_hash text NOT NULL,
    display_name text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0)
);

CREATE UNIQUE INDEX users_email_normalized_uq ON users (lower(email));

CREATE TABLE verification_tokens (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash bytea NOT NULL UNIQUE,
    purpose text NOT NULL CHECK (purpose IN ('email_verification', 'password_reset')),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT verification_tokens_consumed_at_ck CHECK (consumed_at IS NULL OR consumed_at >= created_at)
);

CREATE INDEX verification_tokens_user_purpose_idx ON verification_tokens (user_id, purpose, expires_at);

-- +goose Down
DROP TABLE verification_tokens;
DROP TABLE users;
