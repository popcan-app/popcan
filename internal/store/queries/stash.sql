-- name: StashInsert :exec
INSERT INTO stash_entries (id, kind, name, slug, username, note, sealed, ref, meta, sites, apps, devices, by_kind, by_name, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: StashGet :one
SELECT * FROM stash_entries WHERE id = ?;

-- name: StashBySlug :one
SELECT * FROM stash_entries WHERE slug = ?;

-- name: StashList :many
SELECT id, kind, name, slug, username, ref, by_kind, by_name, created_at, updated_at FROM stash_entries
WHERE (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = sqlc.arg(kind))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(lower(name || ' ' || slug), lower(sqlc.arg(q))) > 0)
  AND (CAST(sqlc.arg(app) AS TEXT) = '' OR EXISTS (SELECT 1 FROM json_each(stash_entries.apps) WHERE json_each.value = sqlc.arg(app)))
  AND (lower(name) > lower(sqlc.arg(after_name)) OR (lower(name) = lower(sqlc.arg(after_name)) AND id > sqlc.arg(after_id)))
ORDER BY lower(name), id
LIMIT sqlc.arg(lim);

-- name: StashKindCounts :many
SELECT kind, COUNT(*) AS n FROM stash_entries GROUP BY kind ORDER BY kind;

-- name: StashCount :one
SELECT COUNT(*) FROM stash_entries;

-- name: StashUpdate :exec
UPDATE stash_entries SET name = ?, slug = ?, username = ?, note = ?, sealed = ?, ref = ?, meta = ?, sites = ?, apps = ?, devices = ?, by_kind = ?, by_name = ?, updated_at = ?, version = version + 1
WHERE id = ?;

-- name: StashReseal :exec
UPDATE stash_entries SET sealed = ? WHERE id = ?;

-- name: StashDelete :execrows
DELETE FROM stash_entries WHERE id = ?;

-- name: StashAddHistory :exec
INSERT INTO stash_history (entry_id, at, actor_kind, actor, change, summary) VALUES (?, ?, ?, ?, ?, ?);

-- name: StashHistory :many
SELECT * FROM stash_history WHERE entry_id = ? ORDER BY id DESC LIMIT ?;

-- name: StashHistoryCount :one
SELECT COUNT(*) FROM stash_history WHERE entry_id = ?;

-- name: StashReadsSince :one
SELECT COUNT(*) FROM stash_history
WHERE entry_id = ? AND actor_kind = ? AND actor = ? AND change = 'read' AND at > sqlc.arg(since) AND at <= sqlc.arg(until);

-- name: StashPruneHistory :exec
DELETE FROM stash_history WHERE stash_history.entry_id = ? AND stash_history.id < ?;
