-- name: BackupPartAdd :exec
INSERT INTO backup_parts (id, backup_id, place, kind, what, state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: BackupPartGet :one
SELECT * FROM backup_parts WHERE id = ?;

-- name: BackupPartsAll :many
SELECT * FROM backup_parts ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: BackupPartStep :execrows
UPDATE backup_parts SET state = sqlc.arg(state), error = sqlc.arg(error), finished_at = sqlc.arg(finished_at) WHERE id = sqlc.arg(id) AND state = sqlc.arg(was);

-- name: BackupPartKept :exec
UPDATE backup_parts SET kept_bytes = ?, kept_until = ? WHERE id = ?;

-- name: BackupPartDelete :execrows
DELETE FROM backup_parts WHERE id = ?;
