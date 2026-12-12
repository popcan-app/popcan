-- name: DeviceExtraList :many
SELECT * FROM device_extras WHERE device = ? ORDER BY extra LIMIT 16;

-- name: DeviceExtraWanted :many
SELECT * FROM device_extras WHERE want != '' ORDER BY device, extra LIMIT 1024;

-- name: DeviceExtraWant :one
INSERT INTO device_extras (device, extra, want, consent, error, updated_at) VALUES (?, ?, ?, ?, '', ?)
ON CONFLICT (device, extra) DO UPDATE SET want = excluded.want, consent = MAX(device_extras.consent, excluded.consent), error = '', updated_at = excluded.updated_at, seq = device_extras.seq + 1
RETURNING seq;

-- name: DeviceExtraDone :exec
UPDATE device_extras SET want = '', error = ?, updated_at = ? WHERE device = ? AND extra = ? AND seq = ?;

-- name: DeviceExtraForget :exec
DELETE FROM device_extras WHERE device = ?;
