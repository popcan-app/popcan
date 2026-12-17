-- name: PlayUpdateList :many
SELECT * FROM play_updates ORDER BY package LIMIT 5000;

-- name: PlayUpdatePut :exec
INSERT INTO play_updates (package, installed_code, version_code, version_name, size, signers, found_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (package) DO UPDATE SET installed_code = excluded.installed_code, version_name = excluded.version_name, size = excluded.size, signers = excluded.signers,
  whats_new = CASE WHEN play_updates.version_code = excluded.version_code THEN play_updates.whats_new ELSE '' END,
  told = CASE WHEN play_updates.version_code = excluded.version_code THEN play_updates.told ELSE 0 END,
  found_at = CASE WHEN play_updates.version_code = excluded.version_code THEN play_updates.found_at ELSE excluded.found_at END, version_code = excluded.version_code;

-- name: PlayUpdateDrop :exec
DELETE FROM play_updates WHERE package = ?;

-- name: PlayUpdateClear :exec
DELETE FROM play_updates;

-- name: PlayUpdateTell :exec
UPDATE play_updates SET whats_new = sqlc.arg(whats_new), told = 1 WHERE package = sqlc.arg(package) AND version_code = sqlc.arg(version_code);

-- name: PlayCheckGet :one
SELECT * FROM play_checks WHERE id = 1;

-- name: PlayCheckPut :exec
UPDATE play_checks SET checked_at = ?, next_at = ?, fails = ?, reason = ?, apps = ? WHERE id = 1;
