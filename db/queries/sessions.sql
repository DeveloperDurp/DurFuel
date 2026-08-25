-- name: CreateSession :one
INSERT INTO sessions (id, user_id, session_token_hash, expires_at) VALUES ($1, $2, $3, $4) RETURNING id, user_id, session_token_hash, expires_at, revoked_at, created_at, last_seen_at, row_version;
-- name: GetActiveSession :one
SELECT id, user_id, session_token_hash, expires_at, revoked_at, created_at, last_seen_at, row_version FROM sessions WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL AND expires_at > $3;
-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = $3, row_version = row_version + 1 WHERE id = $1 AND user_id = $2 AND row_version = $4;

-- name: GetAuthSession :one
SELECT id, user_id, session_token_hash, expires_at, revoked_at, created_at, last_seen_at, row_version
FROM sessions
WHERE session_token_hash = $1 AND revoked_at IS NULL AND expires_at > $2;

-- name: RevokeAllAuthSessions :execrows
UPDATE sessions SET revoked_at = $2, row_version = row_version + 1 WHERE user_id = $1 AND revoked_at IS NULL;

-- name: ListAuthSessions :many
SELECT id, user_id, session_token_hash, expires_at, revoked_at, created_at, last_seen_at, row_version
FROM sessions WHERE user_id = $1 ORDER BY created_at DESC, id DESC;

-- name: RevokeAuthSession :execrows
UPDATE sessions
SET revoked_at = $2, row_version = row_version + 1
WHERE session_token_hash = $1 AND revoked_at IS NULL;

-- name: RotateAuthSession :one
WITH revoked AS (
    UPDATE sessions
    SET revoked_at = $3, row_version = row_version + 1
    WHERE sessions.session_token_hash = $1 AND revoked_at IS NULL AND expires_at > $3
    RETURNING user_id, expires_at
)
INSERT INTO sessions (id, user_id, session_token_hash, expires_at)
SELECT $4, user_id, $2, expires_at FROM revoked
RETURNING id, user_id, session_token_hash, expires_at, revoked_at, created_at, last_seen_at, row_version;
