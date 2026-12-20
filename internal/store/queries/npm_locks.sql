-- name: GetNpmLock :one
SELECT * FROM npm_locks WHERE pins = ?;

-- name: PutNpmLock :exec
INSERT INTO npm_locks (pins, lock, bundle, size, created_at, used_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(pins) DO UPDATE SET bundle = excluded.bundle, size = excluded.size, used_at = excluded.used_at;

-- name: TouchNpmLock :exec
UPDATE npm_locks SET used_at = ? WHERE pins = ?;

-- name: ListNpmBundles :many
SELECT pins, bundle, size FROM npm_locks WHERE bundle != '' ORDER BY used_at DESC, pins;

-- name: DropNpmBundle :exec
UPDATE npm_locks SET bundle = '', size = 0 WHERE pins = ?;
