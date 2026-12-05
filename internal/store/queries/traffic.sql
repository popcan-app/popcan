-- name: GetDeviceCA :one
SELECT cert_pem, key_pem FROM device_ca WHERE device = ?;

-- name: PutDeviceCA :exec
INSERT INTO device_ca (device, cert_pem, key_pem, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (device) DO NOTHING;

-- name: DeleteDeviceCA :exec
DELETE FROM device_ca WHERE device = ?;

-- name: ListTrafficPolicies :many
SELECT * FROM traffic_policies ORDER BY device, package;

-- name: PutTrafficPolicy :exec
INSERT INTO traffic_policies (device, package, mode, consent, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (device, package) DO UPDATE SET mode = excluded.mode, consent = excluded.consent, updated_at = excluded.updated_at;

-- name: DeleteTrafficPolicy :exec
DELETE FROM traffic_policies WHERE device = ? AND package = ?;
