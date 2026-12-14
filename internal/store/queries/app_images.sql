-- name: ListAppImages :many
SELECT path, size, mtime, format, width, height, start, hashes FROM app_image_index WHERE package = ? AND user_id = ? ORDER BY mtime DESC, path;

-- name: UpsertAppImage :exec
INSERT INTO app_image_index (package, user_id, path, size, mtime, format, width, height, start, hashes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
ON CONFLICT (package, user_id, path) DO UPDATE SET size = excluded.size, mtime = excluded.mtime, format = excluded.format,
  width = excluded.width, height = excluded.height, start = excluded.start, hashes = NULL;

-- name: SetAppImageHashes :exec
UPDATE app_image_index SET hashes = ? WHERE package = ? AND user_id = ? AND path = ? AND size = ? AND mtime = ?;

-- name: DeleteAppImage :exec
DELETE FROM app_image_index WHERE package = ? AND user_id = ? AND path = ?;

-- name: CountAppImages :one
SELECT count(*) FROM app_image_index;

-- name: GetAppImageScan :one
SELECT listed_at, full_at FROM app_image_scans WHERE package = ? AND user_id = ?;

-- name: SetAppImageScan :exec
INSERT INTO app_image_scans (package, user_id, listed_at, full_at) VALUES (?, ?, ?, ?)
ON CONFLICT (package, user_id) DO UPDATE SET listed_at = excluded.listed_at, full_at = excluded.full_at;

-- name: OldestAppImageScan :one
SELECT package, user_id FROM app_image_scans ORDER BY listed_at, package, user_id LIMIT 1;

-- name: ForgetAppImages :exec
DELETE FROM app_image_index WHERE package = ? AND user_id = ?;

-- name: ForgetAppImageScan :exec
DELETE FROM app_image_scans WHERE package = ? AND user_id = ?;

-- name: ClearAppImages :exec
DELETE FROM app_image_index;

-- name: ClearAppImageScans :exec
DELETE FROM app_image_scans;

-- name: TrimAppImages :exec
DELETE FROM app_image_index WHERE rowid IN (
  SELECT i.rowid FROM app_image_index AS i WHERE i.package = sqlc.arg(package) AND i.user_id = sqlc.arg(user_id) ORDER BY i.mtime, i.path LIMIT sqlc.arg(n));
