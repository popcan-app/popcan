-- name: GetModelRole :one
SELECT * FROM model_roles WHERE role = ?;

-- name: PutModelRole :exec
INSERT INTO model_roles (role, connection, model, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(role) DO UPDATE SET connection = excluded.connection, model = excluded.model, updated_at = excluded.updated_at;

-- name: DeleteModelRole :exec
DELETE FROM model_roles WHERE role = ?;
