-- name: AppPolicyPut :exec
INSERT INTO app_policies (device, package, open_rule, send_rule, pay_rule, delete_rule, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (device, package) DO UPDATE SET open_rule = excluded.open_rule, send_rule = excluded.send_rule, pay_rule = excluded.pay_rule, delete_rule = excluded.delete_rule, updated_at = excluded.updated_at;

-- name: AppPolicyDelete :exec
DELETE FROM app_policies WHERE device = ? AND package = ?;

-- name: AppPolicyGet :one
SELECT open_rule, send_rule, pay_rule, delete_rule FROM app_policies WHERE device = ? AND package = ?;

-- name: AppPolicyGuarded :many
SELECT package FROM app_policies WHERE device = ? AND open_rule IN ('ask', 'never') ORDER BY package LIMIT 5000;

-- name: AppPoliciesForget :exec
DELETE FROM app_policies WHERE device = sqlc.arg(device) AND package LIKE CAST(sqlc.arg(copies) AS TEXT);
