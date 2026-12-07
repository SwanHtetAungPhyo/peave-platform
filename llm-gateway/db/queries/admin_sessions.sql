-- name: CreateAdminSession :exec
-- Also removes every expired session.
WITH expired AS (
    DELETE FROM admin_sessions WHERE expires_at <= now()
)
INSERT INTO admin_sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3);

-- name: GetAdminSessionUser :one
SELECT users.id FROM admin_sessions JOIN users ON users.id = admin_sessions.user_id
WHERE token_hash = $1 AND expires_at > now() AND users.is_admin;

-- name: DeleteAdminSession :exec
DELETE FROM admin_sessions WHERE token_hash = $1;
