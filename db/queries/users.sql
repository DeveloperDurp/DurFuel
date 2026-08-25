-- name: CreateUser :one
INSERT INTO users (id, email, password_hash, display_name) VALUES ($1, $2, $3, $4) RETURNING id, email, password_hash, verified_at, display_name, created_at, updated_at, row_version;
-- name: GetUser :one
SELECT id, email, password_hash, verified_at, display_name, created_at, updated_at, row_version FROM users WHERE id = $1;
-- name: GetUserByEmail :one
SELECT id, email, password_hash, verified_at, display_name, created_at, updated_at, row_version FROM users WHERE lower(email) = lower($1);

-- name: SetUserVerified :execrows
UPDATE users SET verified_at = $2, updated_at = $2, row_version = row_version + 1 WHERE id = $1 AND verified_at IS NULL;

-- name: UpdateUserPassword :execrows
UPDATE users SET password_hash = $2, updated_at = $3, row_version = row_version + 1 WHERE id = $1;
-- name: CreateToken :one
INSERT INTO personal_access_tokens (id, user_id, token_hash, name, expires_at) VALUES ($1, $2, $3, $4, $5) RETURNING id, user_id, token_hash, name, expires_at, revoked_at, created_at, last_used_at, row_version;
-- name: GetToken :one
SELECT id, user_id, token_hash, name, expires_at, revoked_at, created_at, last_used_at, row_version FROM personal_access_tokens WHERE id = $1 AND user_id = $2;
-- name: RevokeToken :execrows
UPDATE personal_access_tokens SET revoked_at = $3, row_version = row_version + 1 WHERE id = $1 AND user_id = $2 AND row_version = $4;
