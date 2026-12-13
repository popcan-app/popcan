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

-- name: SetAssetUpgrade :exec
UPDATE assets SET upgrade = sqlc.arg(state) WHERE id = sqlc.arg(id) AND upgrade = sqlc.arg(from_state);

-- name: MarkAssetPending :exec
UPDATE assets SET upgrade = 'pending', upgrade_matcher = sqlc.arg(matcher)
WHERE id = sqlc.arg(id) AND (upgrade = '' OR (upgrade = 'kept' AND upgrade_matcher < sqlc.arg(matcher)));

-- name: SettlePendingAssets :exec
UPDATE assets SET upgrade = 'kept' WHERE upgrade = 'pending';

-- name: UpgradeAsset :exec
UPDATE assets SET mime = ?, size = ?, width = ?, height = ?, upgrade = 'upgraded', upgraded_from_width = ?, upgraded_from_height = ? WHERE id = ?;

-- name: ListAssetsByOwner :many
SELECT id, size FROM assets WHERE owner = ? ORDER BY id;
