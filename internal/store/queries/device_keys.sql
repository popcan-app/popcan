-- name: DeviceKeyCreate :exec
INSERT INTO device_keys (id, purpose, app, person, name, hash, created_at)
VALUES (sqlc.arg(id), sqlc.arg(purpose), sqlc.arg(app), sqlc.arg(person), sqlc.arg(name), sqlc.arg(hash), sqlc.arg(now));

-- name: DeviceKeysOfApp :many
SELECT k.id, k.name, k.person, k.created_at, k.used_at, CAST(coalesce(p.name, '') AS TEXT) AS holder
FROM device_keys k LEFT JOIN people p ON p.id = k.person
WHERE k.purpose = 'app' AND k.app = sqlc.arg(app) ORDER BY k.created_at DESC, k.id;

-- name: DeviceKeyForApp :one
SELECT id, person, used_at FROM device_keys WHERE hash = sqlc.arg(hash) AND purpose = 'app' AND app = sqlc.arg(app);

-- name: DeviceKeyMay :one
SELECT EXISTS (
  SELECT 1 FROM device_keys k WHERE k.id = sqlc.arg(id) AND k.purpose = 'app' AND k.app = sqlc.arg(app)
  AND (k.person IS NULL OR EXISTS (SELECT 1 FROM people_apps a WHERE a.person = k.person AND a.app = k.app))
) AS may;

-- name: DeviceKeyUsed :exec
UPDATE device_keys SET used_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND used_at < sqlc.arg(now);

-- name: DeviceKeyDelete :execrows
DELETE FROM device_keys WHERE id = sqlc.arg(id) AND purpose = 'app' AND app = sqlc.arg(app)
AND (CAST(sqlc.arg(person) AS TEXT) = '' OR person = CAST(sqlc.arg(person) AS TEXT));

-- name: DeviceKeysDeleteOf :exec
DELETE FROM device_keys WHERE person = ?;

-- name: DeviceKeysDeleteOfApp :exec
DELETE FROM device_keys WHERE purpose = 'app' AND app = ?;

-- name: DeviceKeysDeleteClosed :exec
DELETE FROM device_keys WHERE device_keys.person = sqlc.arg(person) AND device_keys.purpose = 'app'
AND device_keys.app NOT IN (SELECT a.app FROM people_apps a WHERE a.person = sqlc.arg(person));
