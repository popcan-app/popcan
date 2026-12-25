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
WHERE (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
  AND (CAST(sqlc.arg(phone) AS INTEGER) = -1 OR CAST(sqlc.arg(phone) AS INTEGER) = (device != ''))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: BackupDone :many
SELECT * FROM backups WHERE status = 'done' AND pinned = 0 AND trigger NOT IN ('weekly', 'before-restore') AND (device = '' OR trigger != 'manual') AND device = sqlc.arg(device) ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(lim);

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
SELECT COUNT(*) AS n, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes, COUNT(CASE WHEN device != '' THEN 1 END) AS phone_n,
  CAST(COALESCE(SUM(CASE WHEN device != '' THEN size ELSE 0 END), 0) AS INTEGER) AS phone_bytes
FROM backups WHERE status = 'done';

-- name: BackupLastSize :one
SELECT CAST(COALESCE((SELECT b.size FROM backups b WHERE b.status = 'done' AND b.size > 0 AND (b.device != '') = CAST(sqlc.arg(phone) AS INTEGER) ORDER BY b.created_at DESC, b.id DESC LIMIT 1), 0) AS INTEGER);

-- name: BackupCopies :many
SELECT id, status, devices, trigger, label, pinned, created_at FROM backups WHERE device != '' OR devices != '[]' LIMIT ?;

-- name: BackupDelete :exec
DELETE FROM backups WHERE id = ?;

-- name: BackupSetPinned :exec
UPDATE backups SET pinned = ? WHERE id = ?;

-- name: BackupsWithKey :one
SELECT COUNT(*) FROM backups WHERE key_id = ? AND status = 'done';

-- name: BackupsSealed :one
SELECT COUNT(*) FROM backups WHERE key_id != '' AND status = 'done';
