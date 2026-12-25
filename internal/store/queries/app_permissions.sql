-- name: AppPermissionChoiceSet :exec
INSERT INTO app_permission_choices (device_id, package, grp, level, at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (device_id, package, grp) DO UPDATE SET level = excluded.level, at = excluded.at;

-- name: AppPermissionChoiceDelete :exec
DELETE FROM app_permission_choices WHERE device_id = ? AND package = ? AND grp = ?;

-- name: AppPermissionChoice :many
SELECT level FROM app_permission_choices WHERE device_id = ? AND package = ? AND grp = ?;

-- name: AppPermissionChoices :many
SELECT package, grp, level FROM app_permission_choices WHERE device_id = ? ORDER BY package, grp LIMIT 20000;

-- name: AppAccessChoiceSet :exec
INSERT INTO app_access_choices (device_id, package, name, value, at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (device_id, package, name) DO UPDATE SET value = excluded.value, at = excluded.at;

-- name: AppAccessChoiceDelete :exec
DELETE FROM app_access_choices WHERE device_id = ? AND package = ? AND name = ?;

-- name: AppAccessChoicesOf :many
SELECT name, value FROM app_access_choices WHERE device_id = ? AND package = ? ORDER BY name;

-- name: AppAccessChoices :many
SELECT package, name, value FROM app_access_choices WHERE device_id = ? ORDER BY package, name LIMIT 20000;

-- name: AppPermissionChoicesForget :exec
DELETE FROM app_permission_choices WHERE device_id = sqlc.arg(device_id) AND package LIKE CAST(sqlc.arg(copies) AS TEXT);

-- name: AppAccessChoicesForget :exec
DELETE FROM app_access_choices WHERE device_id = sqlc.arg(device_id) AND package LIKE CAST(sqlc.arg(copies) AS TEXT);
