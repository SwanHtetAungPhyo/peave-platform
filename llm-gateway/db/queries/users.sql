-- name: CreateUser :one
INSERT INTO users (id, name, is_admin) VALUES ($1, $2, $3) RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: ListUsers :many
SELECT * FROM users WHERE id > @after ORDER BY id LIMIT @max_rows;

-- name: UpdateUser :one
UPDATE users SET name = $2, is_admin = $3 WHERE id = $1 RETURNING *;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;
