-- name: AppPermissionChoiceSet :exec
INSERT INTO app_permission_choices (device_id, package, grp, level, at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (device_id, package, grp) DO UPDATE SET level = excluded.level, at = excluded.at;

-- name: AppPermissionChoiceDelete :exec
DELETE FROM app_permission_choices WHERE device_id = ? AND package = ? AND grp = ?;

-- name: AppPermissionChoices :many
SELECT package, grp, level FROM app_permission_choices WHERE device_id = ? ORDER BY package, grp LIMIT 20000;
