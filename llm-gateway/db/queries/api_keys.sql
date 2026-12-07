-- name: CreateAPIKey :one
INSERT INTO api_keys (id, team_id, name, scope, secret_hash, expires_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: GetAPIKey :one
SELECT * FROM api_keys WHERE id = $1;

-- name: ListAPIKeys :many
SELECT * FROM api_keys
WHERE id > @after AND (sqlc.narg(team_id)::text IS NULL OR team_id = sqlc.narg(team_id))
ORDER BY id LIMIT @max_rows;

-- name: UpdateAPIKey :one
UPDATE api_keys SET name = $2, expires_at = $3 WHERE id = $1 RETURNING *;

-- name: RevokeAPIKey :execrows
UPDATE api_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id = $1;

-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = now()
WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: GetAPIKeyWithTeam :one
SELECT sqlc.embed(api_keys), teams.requests_per_minute
FROM api_keys JOIN teams ON teams.id = api_keys.team_id
WHERE api_keys.id = $1;
