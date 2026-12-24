-- name: BackupInsert :exec
INSERT INTO backups (id, trigger, status, created_at, device, label, key_id) VALUES (?, ?, 'running', ?, ?, ?, ?);

-- name: BackupFinish :exec
UPDATE backups SET status = 'done', finished_at = ?, size = ?, parts = ?, devices = ?, contents = ? WHERE id = ?;

-- name: BackupFail :exec
UPDATE backups SET status = 'failed', finished_at = ?, error = ? WHERE id = ?;

-- name: BackupInterrupted :exec
UPDATE backups SET status = 'failed', finished_at = ?, error = 'interrupted' WHERE status = 'running';

-- name: BackupRows :many
SELECT * FROM backups ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: BackupClear :exec
DELETE FROM backups;

-- name: BackupPut :exec
INSERT OR REPLACE INTO backups (id, trigger, status, created_at, finished_at, size, parts, devices, error, pinned, device, label, key_id, contents)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: BackupGet :one
SELECT * FROM backups WHERE id = ?;

-- name: BackupList :many
SELECT * FROM backups
WHERE created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: BackupDone :many
SELECT * FROM backups WHERE status = 'done' AND pinned = 0 AND trigger != 'weekly' AND device = sqlc.arg(device) ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: BackupDeviceKeys :many
SELECT DISTINCT device FROM backups WHERE status = 'done' AND pinned = 0 ORDER BY device LIMIT 1000;

-- name: BackupFailedBefore :many
SELECT id FROM backups WHERE status = 'failed' AND error NOT IN ('damaged', 'newer') AND created_at < ? ORDER BY created_at, id LIMIT 100;

-- name: BackupUnread :many
SELECT id FROM backups WHERE status = 'failed' AND error IN ('damaged', 'newer') ORDER BY created_at, id LIMIT ?;

-- name: BackupLastScheduled :one
SELECT CAST(COALESCE(MAX(created_at), 0) AS INTEGER) FROM backups WHERE trigger = 'schedule';

-- name: BackupLast :many
SELECT * FROM backups ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: BackupWeekly :many
SELECT * FROM backups WHERE status = 'done' AND trigger = 'weekly' ORDER BY created_at DESC, id DESC LIMIT 100;

-- name: BackupLastPhone :one
SELECT CAST(COALESCE(MAX(finished_at), 0) AS INTEGER) FROM backups WHERE status = 'done' AND device != '';

-- name: BackupTotals :one
SELECT COUNT(*) AS n, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes FROM backups WHERE status = 'done';

-- name: BackupDelete :exec
DELETE FROM backups WHERE id = ?;

-- name: BackupSetPinned :exec
UPDATE backups SET pinned = ? WHERE id = ?;

-- name: BackupKeyGet :one
SELECT * FROM backup_key WHERE id = 1;

-- name: BackupKeyPut :exec
INSERT INTO backup_key (id, key_id, public_key, created_at) VALUES (1, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET key_id = excluded.key_id, public_key = excluded.public_key, created_at = excluded.created_at;

-- name: BackupKeyDelete :exec
DELETE FROM backup_key WHERE id = 1;
