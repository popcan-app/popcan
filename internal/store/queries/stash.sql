-- name: StashInsert :exec
INSERT INTO stash_entries (id, kind, name, slug, username, email, note, sealed, ref, meta, access, sites, apps, devices, has_password, has_code, own, no_clients, by_kind, by_name, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: StashGet :one
SELECT * FROM stash_entries WHERE id = ?;

-- name: StashBySlug :one
SELECT * FROM stash_entries WHERE slug = ?;

-- name: StashList :many
SELECT id, kind, name, slug, username, email, ref, access, has_password, has_code, by_kind, by_name, created_at, updated_at, passkeys
FROM stash_entries
WHERE own = 0
  AND (CAST(sqlc.arg(holds) AS TEXT) = '' OR sqlc.arg(holds) = 'password' AND has_password = 1 OR sqlc.arg(holds) = 'code' AND has_code = 1
    OR sqlc.arg(holds) = 'passkey' AND passkeys > 0)
  AND (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = sqlc.arg(kind))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(lower(name || ' ' || slug), lower(sqlc.arg(q))) > 0)
  AND (CAST(sqlc.arg(app) AS TEXT) = '' OR EXISTS (SELECT 1 FROM json_each(stash_entries.apps) WHERE json_each.value = sqlc.arg(app)))
  AND (lower(name) > lower(sqlc.arg(after_name)) OR (lower(name) = lower(sqlc.arg(after_name)) AND id > sqlc.arg(after_id)))
ORDER BY lower(name), id
LIMIT sqlc.arg(lim);

-- name: StashKindCounts :many
SELECT kind, COUNT(*) AS n FROM stash_entries WHERE own = 0 GROUP BY kind ORDER BY kind;

-- name: StashHeldCounts :one
SELECT COUNT(CASE WHEN has_password = 1 THEN 1 END) AS passwords, COUNT(CASE WHEN has_code = 1 THEN 1 END) AS codes,
  COUNT(CASE WHEN stash_entries.passkeys > 0 THEN 1 END) AS keyed
FROM stash_entries WHERE own = 0 AND kind = 'login';

-- name: StashListed :one
SELECT COUNT(*) FROM stash_entries WHERE own = 0;

-- name: StashCount :one
SELECT COUNT(*) FROM stash_entries;

-- name: StashUpdate :exec
UPDATE stash_entries SET name = ?, slug = ?, username = ?, email = ?, note = ?, sealed = ?, ref = ?, meta = ?, access = ?, sites = ?, apps = ?, devices = ?, has_password = ?, has_code = ?, by_kind = ?, by_name = ?, updated_at = ?, version = version + 1
WHERE id = ?;

-- name: StashAllowClients :exec
UPDATE stash_entries SET no_clients = 0 WHERE id = ?;

-- name: StashOldKinds :many
SELECT * FROM stash_entries WHERE kind IN ('password', 'otp', 'passkey') ORDER BY id;

-- name: StashToLogin :exec
UPDATE stash_entries SET kind = 'login', sealed = ?, ref = ?, has_password = ?, has_code = ? WHERE id = ?;

-- name: StashPasskeyAdd :exec
INSERT INTO stash_passkeys (id, entry_id, rp_id, username, sealed, created_at, last_used) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: StashCountPasskeys :exec
UPDATE stash_entries SET passkeys = (SELECT COUNT(*) FROM stash_passkeys WHERE stash_passkeys.entry_id = stash_entries.id) WHERE stash_entries.id = ?;

-- name: StashPasskeysOf :many
SELECT * FROM stash_passkeys WHERE entry_id = ? ORDER BY created_at, id;

-- name: StashPasskeyList :many
SELECT p.* FROM stash_passkeys p JOIN stash_entries e ON e.id = p.entry_id
WHERE (CAST(sqlc.arg(rp_id) AS TEXT) = '' OR p.rp_id = sqlc.arg(rp_id)) ORDER BY p.created_at DESC, p.id LIMIT sqlc.arg(lim);

-- name: StashPasskeyUsed :execrows
UPDATE stash_passkeys SET last_used = ? WHERE id = ?;

-- name: StashPasskeyMark :exec
UPDATE stash_passkeys SET mark = ? WHERE id = ?;

-- name: StashTouch :exec
UPDATE stash_entries SET by_kind = ?, by_name = ?, updated_at = ?, version = version + 1 WHERE id = ?;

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
