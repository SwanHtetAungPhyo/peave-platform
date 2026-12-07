-- name: PutMember :one
INSERT INTO team_user_relation (relation_id, team_id, user_id, position, is_active_member) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (team_id, user_id) DO UPDATE
SET position = excluded.position, is_active_member = excluded.is_active_member
RETURNING *;

-- name: GetMember :one
SELECT * FROM team_user_relation WHERE team_id = $1 AND user_id = $2;

-- name: ListMembers :many
SELECT * FROM team_user_relation WHERE team_id = $1 AND user_id > @after ORDER BY user_id LIMIT @max_rows;

-- name: DeleteMember :execrows
DELETE FROM team_user_relation WHERE team_id = $1 AND user_id = $2;
