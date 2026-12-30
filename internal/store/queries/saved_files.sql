-- name: SavedFilePut :exec
INSERT INTO saved_files (profile, path, id, app, kind, name, type, size, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (profile, path) DO UPDATE SET id = excluded.id, app = excluded.app, kind = excluded.kind, name = excluded.name, type = excluded.type, size = excluded.size, at = excluded.at;

-- name: SavedFileGet :one
SELECT * FROM saved_files WHERE profile = ? AND path = ?;

-- name: SavedFileList :many
SELECT * FROM saved_files
WHERE (CAST(sqlc.arg(app) AS TEXT) = '' OR app = CAST(sqlc.arg(app) AS TEXT)) AND (CAST(sqlc.arg(profile) AS INTEGER) < 0 OR profile = CAST(sqlc.arg(profile) AS INTEGER))
  AND (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = CAST(sqlc.arg(kind) AS TEXT)) AND at < sqlc.arg(before)
ORDER BY at DESC, id DESC LIMIT sqlc.arg(most);

-- name: SavedFileApps :many
SELECT app, profile, COUNT(*) AS files FROM saved_files GROUP BY app, profile ORDER BY files DESC, app, profile LIMIT 500;

-- name: SavedFilesIn :many
SELECT * FROM saved_files WHERE profile = CAST(sqlc.arg(profile) AS INTEGER) AND substr(path, 1, length(CAST(sqlc.arg(folder) AS TEXT))) = CAST(sqlc.arg(folder) AS TEXT) ORDER BY path LIMIT 5000;

-- name: SavedFileForget :exec
DELETE FROM saved_files WHERE profile = CAST(sqlc.arg(profile) AS INTEGER) AND (path = CAST(sqlc.arg(path) AS TEXT) OR substr(path, 1, length(CAST(sqlc.arg(path) AS TEXT)) + 1) = CAST(sqlc.arg(path) AS TEXT) || '/');

-- name: SavedFileMove :exec
UPDATE saved_files SET path = CAST(sqlc.arg(target) AS TEXT) || substr(path, length(CAST(sqlc.arg(path) AS TEXT)) + 1) WHERE profile = CAST(sqlc.arg(profile) AS INTEGER) AND (path = CAST(sqlc.arg(path) AS TEXT) OR substr(path, 1, length(CAST(sqlc.arg(path) AS TEXT)) + 1) = CAST(sqlc.arg(path) AS TEXT) || '/');

-- name: SavedFileName :exec
UPDATE saved_files SET name = ? WHERE profile = ? AND path = ?;

-- name: SavedFilePrune :exec
DELETE FROM saved_files WHERE rowid IN (SELECT rowid FROM saved_files ORDER BY at DESC, id DESC LIMIT -1 OFFSET ?);

-- name: SavedFilesHeard :one
SELECT last FROM saved_files_heard WHERE slot = 1;

-- name: SavedFilesHear :exec
INSERT INTO saved_files_heard (slot, last) VALUES (1, ?) ON CONFLICT (slot) DO UPDATE SET last = excluded.last;

-- name: SavedFilesUnhear :exec
DELETE FROM saved_files_heard;

-- name: SavedFilesClear :exec
DELETE FROM saved_files;

-- name: SavedFilesForgetProfile :exec
DELETE FROM saved_files WHERE profile = ?;
