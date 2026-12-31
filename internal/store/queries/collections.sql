-- name: CollectionGet :one
SELECT * FROM collections WHERE name = ?;

-- name: CollectionChanges :many
SELECT object, rev, gone FROM collection_objects
WHERE collection = ? AND rev > ? ORDER BY rev LIMIT ?;

-- name: CollectionPresent :many
SELECT object, rev, gone FROM collection_objects
WHERE collection = ? AND rev > ? AND gone = 0 ORDER BY rev LIMIT ?;

-- name: CollectionForgetUpTo :one
SELECT CAST(COALESCE(MAX(rev), 0) AS INTEGER) FROM collection_objects WHERE gone = 1 AND at < sqlc.arg(before);

-- name: CollectionCrowd :one
SELECT CAST(COALESCE((SELECT rev FROM collection_objects WHERE gone = 1 ORDER BY rev DESC LIMIT 1 OFFSET sqlc.arg(keep)), 0) AS INTEGER);

-- name: CollectionSince :exec
UPDATE collections SET since = (SELECT MAX(rev) FROM collection_objects o WHERE o.collection = collections.name AND o.gone = 1 AND o.rev <= sqlc.arg(rev))
WHERE EXISTS (SELECT 1 FROM collection_objects o WHERE o.collection = collections.name AND o.gone = 1 AND o.rev <= sqlc.arg(rev));

-- name: CollectionForget :exec
DELETE FROM collection_objects WHERE gone = 1 AND rev <= ?;

-- name: CollectionsEmptied :exec
DELETE FROM collections WHERE NOT EXISTS (SELECT 1 FROM collection_objects o WHERE o.collection = collections.name);
