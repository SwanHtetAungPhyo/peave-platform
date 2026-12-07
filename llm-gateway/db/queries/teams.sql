-- name: PutTeam :one
INSERT INTO teams (id, name, requests_per_minute, allowed_models) VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO UPDATE
SET name = excluded.name, requests_per_minute = excluded.requests_per_minute, allowed_models = excluded.allowed_models
RETURNING *;

-- name: CreateTeamIfMissing :exec
INSERT INTO teams (id, name) VALUES ($1, $1) ON CONFLICT (id) DO NOTHING;

-- name: GetTeam :one
SELECT * FROM teams WHERE id = $1;

-- name: ListTeams :many
SELECT * FROM teams WHERE id > @after ORDER BY id LIMIT @max_rows;

-- name: DeleteTeam :execrows
-- Fails on the foreign key while the team has a key that is not revoked.
WITH revoked AS (
    DELETE FROM api_keys WHERE team_id = $1 AND revoked_at IS NOT NULL
)
DELETE FROM teams WHERE teams.id = $1;
