-- name: StashEarlierAdd :exec
INSERT INTO stash_earlier (id, entry_id, at, actor_kind, actor, setter, sealed) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: StashEarlierOf :many
SELECT * FROM stash_earlier WHERE entry_id = ? ORDER BY n DESC;

-- name: StashEarlierGet :one
SELECT * FROM stash_earlier WHERE entry_id = ? AND id = ?;

-- name: StashEarlierDelete :execrows
DELETE FROM stash_earlier WHERE entry_id = ? AND id = ?;

-- name: StashEarlierPrune :exec
DELETE FROM stash_earlier WHERE stash_earlier.entry_id = sqlc.arg(entry_id) AND stash_earlier.setter = sqlc.arg(setter)
  AND stash_earlier.n NOT IN (SELECT e.n FROM stash_earlier e WHERE e.entry_id = sqlc.arg(entry_id) AND e.setter = sqlc.arg(setter) ORDER BY e.n DESC LIMIT sqlc.arg(keep));
