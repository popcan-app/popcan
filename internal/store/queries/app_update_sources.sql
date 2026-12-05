-- name: AppUpdateSourceList :many
SELECT * FROM app_update_sources ORDER BY created_at, id LIMIT 32;

-- name: AppUpdateSourceCount :one
SELECT COUNT(*) FROM app_update_sources;

-- name: AppUpdateSourceCreate :exec
INSERT INTO app_update_sources (id, name, url, created_at) VALUES (?, ?, ?, ?);

-- name: AppUpdateSourceDelete :execrows
DELETE FROM app_update_sources WHERE id = ?;

-- name: AppUpdateSourceChecked :exec
UPDATE app_update_sources SET checked_at = ?, error = ? WHERE id = ?;
