-- name: AppPolicySet :exec
INSERT INTO app_policies (device, package, agents_blocked, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (device, package) DO UPDATE SET agents_blocked = excluded.agents_blocked, updated_at = excluded.updated_at;

-- name: AppPolicyDelete :exec
DELETE FROM app_policies WHERE device = ? AND package = ?;

-- name: AppPolicyBlocked :many
SELECT package FROM app_policies WHERE device = ? AND agents_blocked = 1 ORDER BY package LIMIT 5000;

-- name: AppPolicyIsBlocked :one
SELECT COUNT(*) FROM app_policies WHERE device = ? AND package = ? AND agents_blocked = 1;

-- name: AppPolicyGet :one
SELECT agents_blocked FROM app_policies WHERE device = ? AND package = ?;
