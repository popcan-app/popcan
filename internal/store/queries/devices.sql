-- name: CreateDevice :exec
INSERT INTO devices (id, name, kind, state, cpu_millis, memory_mib, identity, sidecar_token, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetDevice :one
SELECT * FROM devices WHERE id = ?;

-- name: RenameDevice :exec
UPDATE devices SET name = ?, updated_at = ? WHERE id = ?;

-- name: SetDeviceResources :exec
UPDATE devices SET cpu_millis = ?, memory_mib = ?, updated_at = ? WHERE id = ?;

-- name: SetDeviceState :exec
UPDATE devices SET state = sqlc.arg(state), updated_at = sqlc.arg(updated_at), off_reminded_at = CASE WHEN state = sqlc.arg(state) THEN off_reminded_at ELSE 0 END,
  off_at = CASE WHEN sqlc.arg(state) = 'running' THEN 0 WHEN state = 'running' OR off_at = 0 THEN sqlc.arg(updated_at) ELSE off_at END
WHERE id = sqlc.arg(id);

-- name: SetDeviceOff :exec
UPDATE devices SET off_at = ?, off_reminded_at = ? WHERE id = ?;

-- name: SetDeviceReminded :exec
UPDATE devices SET off_reminded_at = ? WHERE id = ? AND state != 'running';

-- name: SetDeviceMaintenance :exec
UPDATE devices SET maintenance = ? WHERE id = ?;

-- name: SetDeviceContainer :exec
UPDATE devices SET cpu_millis = ?, memory_mib = ?, identity = ?, sidecar_token = ?, peer_uid = ?, data_id = ?, zone = '' WHERE id = ?;

-- name: SetDevicePeerUID :exec
UPDATE devices SET peer_uid = ? WHERE id = ? AND data_id = ? AND peer_uid IS NULL;

-- name: SetDeviceData :exec
UPDATE devices SET data_id = sqlc.arg(data_id), peer_uid = NULL, zone = '' WHERE id = sqlc.arg(id) AND data_id != sqlc.arg(data_id);

-- name: SetDeviceGone :exec
UPDATE devices SET data_id = '', peer_uid = NULL, zone = '', maintenance = '' WHERE id = ?;

-- name: SetDeviceZone :exec
UPDATE devices SET zone = sqlc.arg(zone) WHERE id = sqlc.arg(id) AND data_id = sqlc.arg(data_id);

-- name: SetDeviceCopyPeer :exec
UPDATE devices SET peer_uid = ? WHERE id = ?;

-- name: GetDevicePrefs :one
SELECT * FROM device_prefs WHERE device_id = ?;

-- name: UpsertDevicePrefs :exec
INSERT INTO device_prefs (device_id, keyboard_mode, camera, camera_mode, grant_permissions, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (device_id) DO UPDATE SET
  keyboard_mode = excluded.keyboard_mode,
  camera = excluded.camera,
  camera_mode = excluded.camera_mode,
  grant_permissions = excluded.grant_permissions,
  updated_at = excluded.updated_at;

-- name: PhoneProfiles :many
SELECT user FROM phone_profiles ORDER BY user LIMIT 1000;

-- name: PhoneProfileAdd :exec
INSERT INTO phone_profiles (user) VALUES (?) ON CONFLICT DO NOTHING;

-- name: PhoneProfileDrop :exec
DELETE FROM phone_profiles WHERE user = ?;
