-- name: ListGitKeys :many
SELECT * FROM git_keys ORDER BY created_at, id;

-- name: CountGitKeys :one
SELECT COUNT(*) FROM git_keys;

-- name: GetGitKeyByFingerprint :one
SELECT * FROM git_keys WHERE fingerprint = ?;

-- name: InsertGitKey :exec
INSERT INTO git_keys (id, name, fingerprint, public_key, created_at) VALUES (?, ?, ?, ?, ?);

-- name: DeleteGitKey :execrows
DELETE FROM git_keys WHERE id = ?;

-- name: TouchGitKey :exec
UPDATE git_keys SET last_used_at = ? WHERE id = ?;

-- name: GetGitHost :one
SELECT * FROM git_host WHERE id = 1;

-- name: PutGitHost :exec
INSERT INTO git_host (id, secret_id, public_key, created_at) VALUES (1, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET secret_id = excluded.secret_id, public_key = excluded.public_key, created_at = excluded.created_at;
