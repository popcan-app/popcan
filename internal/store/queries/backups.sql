-- name: BackupInsert :exec
INSERT INTO backups (id, trigger, status, created_at, device, label) VALUES (?, ?, 'running', ?, ?, ?);

-- name: BackupFinish :exec
UPDATE backups SET status = 'done', finished_at = ?, size = ?, parts = ?, devices = ? WHERE id = ?;

-- name: BackupFail :exec
UPDATE backups SET status = 'failed', finished_at = ?, error = ? WHERE id = ?;

-- name: BackupInterrupted :exec
UPDATE backups SET status = 'failed', finished_at = ?, error = 'interrupted' WHERE status = 'running';

-- name: BackupRows :many
SELECT * FROM backups ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: BackupClear :exec
DELETE FROM backups;

-- name: BackupPut :exec
INSERT OR REPLACE INTO backups (id, trigger, status, created_at, finished_at, size, parts, devices, error, pinned, device, label)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: BackupGet :one
SELECT * FROM backups WHERE id = ?;

-- name: BackupList :many
SELECT * FROM backups
WHERE (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: BackupDone :many
SELECT * FROM backups WHERE status = 'done' AND pinned = 0 AND trigger NOT IN ('weekly', 'manual') ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: BackupFailedBefore :many
SELECT id FROM backups WHERE status = 'failed' AND created_at < ? ORDER BY created_at, id LIMIT 100;

-- name: BackupWeekly :many
SELECT * FROM backups WHERE status = 'done' AND trigger = 'weekly' ORDER BY created_at DESC, id DESC LIMIT 100;

-- name: BackupLastPhone :one
SELECT CAST(COALESCE(MAX(finished_at), 0) AS INTEGER) FROM backups WHERE status = 'done';

-- name: BackupTotals :one
SELECT COUNT(*) AS n, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes FROM backups WHERE status = 'done';

-- name: BackupLastSize :one
SELECT CAST(COALESCE((SELECT b.size FROM backups b WHERE b.status = 'done' AND b.size > 0 ORDER BY b.created_at DESC, b.id DESC LIMIT 1), 0) AS INTEGER);

-- name: BackupCopies :many
SELECT id, status, devices, trigger, label, pinned, created_at FROM backups LIMIT ?;

-- name: BackupDelete :exec
DELETE FROM backups WHERE id = ?;

-- name: BackupSetPinned :exec
UPDATE backups SET pinned = ? WHERE id = ?;
