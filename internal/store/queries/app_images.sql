-- name: ListAppImages :many
SELECT path, size, mtime, format, width, height, start, hashes FROM app_image_index WHERE device = ? AND package = ? ORDER BY mtime DESC, path;

-- name: UpsertAppImage :exec
INSERT INTO app_image_index (device, package, path, size, mtime, format, width, height, start, hashes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
ON CONFLICT (device, package, path) DO UPDATE SET size = excluded.size, mtime = excluded.mtime, format = excluded.format,
  width = excluded.width, height = excluded.height, start = excluded.start, hashes = NULL;

-- name: SetAppImageHashes :exec
UPDATE app_image_index SET hashes = ? WHERE device = ? AND package = ? AND path = ? AND size = ? AND mtime = ?;

-- name: DeleteAppImage :exec
DELETE FROM app_image_index WHERE device = ? AND package = ? AND path = ?;

-- name: CountAppImages :one
SELECT count(*) FROM app_image_index;

-- name: GetAppImageScan :one
SELECT listed_at, full_at FROM app_image_scans WHERE device = ? AND package = ?;

-- name: SetAppImageScan :exec
INSERT INTO app_image_scans (device, package, listed_at, full_at) VALUES (?, ?, ?, ?)
ON CONFLICT (device, package) DO UPDATE SET listed_at = excluded.listed_at, full_at = excluded.full_at;

-- name: OldestAppImageScan :one
SELECT device, package FROM app_image_scans ORDER BY listed_at, device, package LIMIT 1;

-- name: ForgetAppImages :exec
DELETE FROM app_image_index WHERE device = ? AND package = ?;

-- name: ForgetAppImageScan :exec
DELETE FROM app_image_scans WHERE device = ? AND package = ?;

-- name: ForgetDeviceAppImages :exec
DELETE FROM app_image_index WHERE device = ?;

-- name: ForgetDeviceAppImageScans :exec
DELETE FROM app_image_scans WHERE device = ?;

-- name: TrimAppImages :exec
DELETE FROM app_image_index WHERE rowid IN (
  SELECT i.rowid FROM app_image_index AS i WHERE i.device = sqlc.arg(device) AND i.package = sqlc.arg(package) ORDER BY i.mtime, i.path LIMIT sqlc.arg(n));
