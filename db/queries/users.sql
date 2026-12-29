-- name: CreateUser :exec
INSERT INTO users (id, email, password_hash) VALUES ($1, $2, $3);
-- name: GetUser :one
SELECT * FROM users WHERE id = $1;
-- name: GetUserByEmail :one
SELECT * FROM users WHERE lower(email) = lower($1);

-- name: SetUserVerified :execrows
UPDATE users SET verified_at = $2, updated_at = $2, row_version = row_version + 1 WHERE id = $1 AND verified_at IS NULL;

-- name: UpdateUserPassword :execrows
UPDATE users SET password_hash = $2, updated_at = $3, row_version = row_version + 1 WHERE id = $1;
