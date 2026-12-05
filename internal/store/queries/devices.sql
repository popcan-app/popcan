-- name: CreateDevice :exec
INSERT INTO devices (id, name, kind, state, cpu_millis, memory_mib, identity, sidecar_token, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetDevice :one
SELECT * FROM devices WHERE id = ?;

-- name: ListDevices :many
SELECT * FROM devices ORDER BY created_at, id;

-- name: CountDevices :one
SELECT COUNT(*) FROM devices;

-- name: RenameDevice :exec
UPDATE devices SET name = ?, updated_at = ? WHERE id = ?;

-- name: SetDeviceResources :exec
UPDATE devices SET cpu_millis = ?, memory_mib = ?, updated_at = ? WHERE id = ?;

-- name: SetDeviceState :exec
UPDATE devices SET state = ?, updated_at = ? WHERE id = ?;

-- name: DeleteDevice :exec
DELETE FROM devices WHERE id = ?;

-- name: SetDevicePeerUID :exec
UPDATE devices SET peer_uid = ? WHERE id = ? AND peer_uid IS NULL;
