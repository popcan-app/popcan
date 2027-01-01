-- name: WalletInsert :exec
INSERT INTO wallet_items (id, kind, parent_id, title, subtitle, app, color, number, code_format, balance, unit, status, deadline, action, action_ref, stash_slug, data, by_kind, by_name, device, created_at, updated_at, actions, package, source_ref, ext_owner, ext_key, code_value, balance_value, profile)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: WalletGet :one
SELECT * FROM wallet_items WHERE id = ?;

-- name: WalletList :many
SELECT * FROM wallet_items
WHERE kind = sqlc.arg(kind)
  AND (CAST(sqlc.arg(live) AS INTEGER) = 0 OR status NOT IN ('expired', 'archived') AND (kind != 'offer' OR deadline = 0 OR deadline > sqlc.arg(now)))
  AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: WalletListOf :many
SELECT * FROM wallet_items
WHERE +kind = CAST(sqlc.arg(kind) AS TEXT) AND parent_id = sqlc.arg(parent_id) AND parent_id != ''
  AND (CAST(sqlc.arg(live) AS INTEGER) = 0 OR status NOT IN ('expired', 'archived') AND (deadline = 0 OR deadline > sqlc.arg(now)))
  AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: WalletLiveOffers :many
SELECT * FROM wallet_items
WHERE kind = 'offer' AND parent_id = sqlc.arg(parent_id) AND parent_id != ''
  AND status NOT IN ('expired', 'archived') AND (deadline = 0 OR deadline > sqlc.arg(now));

-- name: WalletLiveOffersCount :one
SELECT COUNT(*) FROM wallet_items
WHERE kind = 'offer' AND parent_id = sqlc.arg(parent_id) AND parent_id != ''
  AND status NOT IN ('expired', 'archived') AND (deadline = 0 OR deadline > sqlc.arg(now));

-- name: WalletCards :many
SELECT * FROM wallet_items WHERE kind = 'card' AND status != 'archived' ORDER BY updated_at DESC, id;

-- name: WalletNeeds :many
SELECT * FROM wallet_items
WHERE status = 'active' AND deadline > 0 AND action != '' AND kind != 'offer'
ORDER BY deadline, id
LIMIT ?;

-- name: WalletKindCounts :many
SELECT kind, COUNT(*) AS n FROM wallet_items
WHERE status != 'archived' AND (kind != 'offer' OR status != 'expired' AND (deadline = 0 OR deadline > sqlc.arg(now)))
GROUP BY kind ORDER BY kind;

-- name: WalletCount :one
SELECT COUNT(*) FROM wallet_items WHERE kind != 'offer';

-- name: WalletOffersCount :one
SELECT COUNT(*) FROM wallet_items WHERE kind = 'offer';

-- name: WalletUpdate :exec
UPDATE wallet_items SET title = ?, subtitle = ?, app = ?, color = ?, number = ?, code_format = ?, balance = ?, unit = ?, status = ?, deadline = ?, action = ?, action_ref = ?, stash_slug = ?, data = ?, device = ?, updated_at = ?, actions = ?, package = ?, source_ref = ?, code_value = ?, balance_value = ?, profile = ?, ended_at = 0
WHERE id = ?;

-- name: WalletSetStatus :execrows
UPDATE wallet_items SET status = ?, updated_at = ?, ended_at = 0 WHERE id = ?;

-- name: WalletEndOffer :execrows
UPDATE wallet_items SET status = 'expired', updated_at = sqlc.arg(at), ended_at = sqlc.arg(at) WHERE id = sqlc.arg(id);

-- name: WalletPruneEnded :execrows
DELETE FROM wallet_items
WHERE kind = 'offer' AND parent_id = sqlc.arg(parent_id) AND parent_id != '' AND ext_owner = sqlc.arg(ext_owner) AND ext_key != ''
  AND status = 'expired' AND ended_at > 0 AND ended_at < sqlc.arg(before) AND secret_id = '';

-- name: WalletForeignChildren :one
SELECT COUNT(*) FROM wallet_items WHERE parent_id = sqlc.arg(parent_id) AND parent_id != '' AND (ext_owner != sqlc.arg(ext_owner) OR ext_key = '');

-- name: WalletDelete :execrows
DELETE FROM wallet_items WHERE id = ?;

-- name: WalletDeleteChildren :exec
DELETE FROM wallet_items WHERE parent_id = ? AND parent_id != '';

-- name: WalletAddTx :exec
INSERT INTO wallet_tx (item_id, at, kind, what, amount) VALUES (?, ?, ?, ?, ?);

-- name: WalletTx :many
SELECT * FROM wallet_tx WHERE item_id = ? ORDER BY at DESC, id DESC LIMIT ?;

-- name: WalletPruneTx :exec
DELETE FROM wallet_tx WHERE wallet_tx.item_id = ? AND wallet_tx.id < ?;

-- name: WalletBySource :one
SELECT * FROM wallet_items
WHERE source_ref = ? AND source_ref != '' AND kind = 'order'
ORDER BY updated_at DESC, id DESC
LIMIT 1;

-- name: WalletSetSecret :execrows
UPDATE wallet_items SET secret_id = ?, updated_at = ? WHERE id = ?;

-- name: WalletSetLocal :execrows
UPDATE wallet_items SET data = ?, action = ?, updated_at = ? WHERE id = ?;

-- name: WalletSecretIDs :many
SELECT secret_id FROM wallet_items WHERE (id = sqlc.arg(id) OR parent_id = sqlc.arg(id) AND parent_id != '') AND secret_id != '';

-- name: WalletAssetData :many
SELECT CAST(data || ' ' || look AS TEXT) AS data FROM wallet_items WHERE instr(data, 'asset:') > 0 OR instr(look, 'asset:') > 0;

-- name: WalletSetLook :execrows
UPDATE wallet_items SET look = sqlc.arg(look), look_at = sqlc.arg(look_at)
WHERE id = sqlc.arg(id) AND package = sqlc.arg(package);

-- name: WalletSetOfferLooks :execrows
UPDATE wallet_items SET look = sqlc.arg(look), look_at = sqlc.arg(look_at)
WHERE parent_id = sqlc.arg(parent_id) AND parent_id != '' AND kind = 'offer' AND (package = '' OR package = sqlc.arg(package)) AND look != sqlc.arg(look);

-- name: WalletLooksDue :many
SELECT wallet_items.id FROM wallet_items
WHERE wallet_items.package != '' AND wallet_items.look_at < sqlc.arg(before)
  AND (wallet_items.kind != 'offer' OR wallet_items.package != (SELECT c.package FROM wallet_items c WHERE c.id = wallet_items.parent_id))
ORDER BY wallet_items.look_at, wallet_items.id
LIMIT sqlc.arg(lim);

-- name: WalletByKey :one
SELECT * FROM wallet_items WHERE ext_owner = ? AND ext_key = ? AND ext_key != '';

-- name: WalletSetOwner :execrows
UPDATE wallet_items SET ext_owner = sqlc.arg(to_owner) WHERE id = sqlc.arg(id) AND ext_owner = sqlc.arg(from_owner);

-- name: WalletKeyedChildren :many
SELECT id, ext_key FROM wallet_items WHERE parent_id = sqlc.arg(parent_id) AND parent_id != '' AND ext_owner = sqlc.arg(ext_owner) AND ext_key != '' ORDER BY id;

-- name: WalletAgentsChildren :many
SELECT id, ext_owner, ext_key FROM wallet_items
WHERE parent_id = sqlc.arg(parent_id) AND parent_id != '' AND by_kind IN ('agent', 'mcp', 'task')
  AND ext_owner NOT LIKE 'skill:%' AND ext_owner NOT LIKE 'owner:%'
ORDER BY id;

-- name: WalletTake :execrows
UPDATE wallet_items SET ext_owner = sqlc.arg(ext_owner), ext_key = sqlc.arg(ext_key) WHERE id = sqlc.arg(id) AND ext_owner = sqlc.arg(from_owner);

-- name: WalletKeysTaken :many
SELECT ext_key FROM wallet_items WHERE ext_owner = sqlc.arg(ext_owner) AND ext_key IN (sqlc.slice(keys));

-- name: WalletOwnedOffers :many
SELECT * FROM wallet_items
WHERE +kind = 'offer' AND parent_id = sqlc.arg(parent_id) AND parent_id != '' AND ext_owner = sqlc.arg(ext_owner) AND ext_key != ''
ORDER BY created_at, id;

-- name: WalletSetBy :execrows
UPDATE wallet_items SET by_kind = ?, by_name = ? WHERE id = ?;

-- name: WalletByOwner :many
SELECT id, parent_id, secret_id FROM wallet_items WHERE ext_owner = ? ORDER BY parent_id <> '', id;
