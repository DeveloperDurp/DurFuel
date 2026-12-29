-- name: CreateVerificationToken :one
INSERT INTO verification_tokens (id, user_id, token_hash, purpose, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, user_id, token_hash, purpose, expires_at, consumed_at, created_at;

-- name: ConsumeVerificationToken :one
UPDATE verification_tokens
SET consumed_at = GREATEST($2, created_at)
WHERE token_hash = $1 AND consumed_at IS NULL AND expires_at > $2
RETURNING id, user_id, token_hash, purpose, expires_at, consumed_at, created_at;

-- name: RevokeVerificationToken :execrows
UPDATE verification_tokens
SET consumed_at = GREATEST($2, created_at)
WHERE token_hash = $1 AND consumed_at IS NULL;

-- name: HasLivePasswordReset :one
SELECT EXISTS (
    SELECT 1 FROM verification_tokens
    WHERE token_hash = $1 AND purpose = 'password_reset'
      AND consumed_at IS NULL AND expires_at > $2
);
