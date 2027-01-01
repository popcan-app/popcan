-- name: GetAsset :one
SELECT * FROM assets WHERE id = ?;

-- name: InsertAsset :exec
INSERT INTO assets (id, mime, size, width, height, owner, created_at, last_used) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: TouchAsset :exec
UPDATE assets SET last_used = ? WHERE id = ?;

-- name: CountAssets :one
SELECT count(*) FROM assets;

-- name: CountAssetsByOwner :one
SELECT count(*) FROM assets WHERE owner = ?;

-- name: ListAssetsUnusedSince :many
SELECT id FROM assets WHERE last_used < ? ORDER BY id;

-- name: ListAssetIDs :many
SELECT id FROM assets ORDER BY id;

-- name: DeleteAsset :exec
DELETE FROM assets WHERE id = ?;

-- name: SumAssetSize :one
SELECT CAST(coalesce(sum(size), 0) AS INTEGER) FROM assets;

-- name: ListOwnerAssetsUnusedSince :many
SELECT id FROM assets WHERE owner = ? AND last_used < ? ORDER BY last_used, id;

-- name: ListAssetsByOwner :many
SELECT id, size FROM assets WHERE owner = ? ORDER BY id;

-- name: ListAssetsAmong :many
SELECT id FROM assets WHERE id IN (sqlc.slice(ids));
