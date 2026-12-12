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

-- name: GetDevicePrefs :one
SELECT * FROM device_prefs WHERE device_id = ?;

-- name: UpsertDevicePrefs :exec
INSERT INTO device_prefs (device_id, mode, idle_minutes, keyboard_mode, camera, camera_mode, grant_permissions, wake_for_push, wake_minutes, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (device_id) DO UPDATE SET
  mode = excluded.mode,
  idle_minutes = excluded.idle_minutes,
  keyboard_mode = excluded.keyboard_mode,
  camera = excluded.camera,
  camera_mode = excluded.camera_mode,
  grant_permissions = excluded.grant_permissions,
  wake_for_push = excluded.wake_for_push,
  wake_minutes = excluded.wake_minutes,
  updated_at = excluded.updated_at;

-- name: ListDevicePrefs :many
SELECT * FROM device_prefs ORDER BY device_id;
