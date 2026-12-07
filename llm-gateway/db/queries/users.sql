-- name: CreateUser :one
INSERT INTO users (id, name, is_admin, password_hash) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: ListUsers :many
SELECT * FROM users WHERE id > @after ORDER BY id LIMIT @max_rows;

-- name: UpdateUser :one
-- Keeps the password if password_hash is NULL. A new password, or losing admin
-- access, ends the user's sessions.
WITH ended AS (
    DELETE FROM admin_sessions
    WHERE user_id = @id AND (sqlc.narg(password_hash)::text IS NOT NULL OR NOT @is_admin::boolean)
)
UPDATE users SET name = @name, is_admin = @is_admin, password_hash = coalesce(sqlc.narg(password_hash), password_hash)
WHERE users.id = @id RETURNING *;

-- name: PutAdmin :exec
-- Creates an admin, or makes an existing user one and replaces the password.
WITH ended AS (
    DELETE FROM admin_sessions WHERE user_id = @id
)
INSERT INTO users (id, name, is_admin, password_hash) VALUES (@id, @name, true, @password_hash)
ON CONFLICT (id) DO UPDATE SET is_admin = true, password_hash = excluded.password_hash;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;
