-- name: BackupInsert :exec
INSERT INTO backups (id, trigger, status, created_at) VALUES (?, ?, 'running', ?);

-- name: BackupFinish :exec
UPDATE backups SET status = 'done', finished_at = ?, size = ?, parts = ?, devices = ? WHERE id = ?;

-- name: BackupFail :exec
UPDATE backups SET status = 'failed', finished_at = ?, error = ? WHERE id = ?;

-- name: BackupInterrupted :exec
UPDATE backups SET status = 'failed', finished_at = ?, error = 'interrupted' WHERE status = 'running';

-- name: BackupGet :one
SELECT * FROM backups WHERE id = ?;

-- name: BackupList :many
SELECT * FROM backups
WHERE created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: BackupDone :many
SELECT * FROM backups WHERE status = 'done' ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: BackupFailedBefore :many
SELECT id FROM backups WHERE status = 'failed' AND created_at < ? ORDER BY created_at, id LIMIT 100;

-- name: BackupLastScheduled :one
SELECT CAST(COALESCE(MAX(created_at), 0) AS INTEGER) FROM backups WHERE trigger = 'schedule';

-- name: BackupLast :many
SELECT * FROM backups ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: BackupTotals :one
SELECT COUNT(*) AS n, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes FROM backups WHERE status = 'done';

-- name: BackupDelete :exec
DELETE FROM backups WHERE id = ?;
