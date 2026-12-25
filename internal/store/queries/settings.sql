-- name: GetSetting :one
SELECT value FROM settings WHERE key = ?;

-- name: SettingTimes :many
SELECT key, updated_at FROM settings LIMIT 1000;

-- name: PutSetting :exec
INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

-- name: DeleteSetting :exec
DELETE FROM settings WHERE key = ?;

-- name: AddAudit :exec
INSERT INTO audit (at, actor, action, target, detail) VALUES (?, ?, ?, ?, ?);

-- name: ListAudit :many
SELECT * FROM audit WHERE id < ? ORDER BY id DESC LIMIT ?;
