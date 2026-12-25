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
WHERE own = 0 AND deleted_at = 0 AND joined_into = ''
  AND (CAST(sqlc.arg(holds) AS TEXT) = '' OR sqlc.arg(holds) = 'password' AND has_password = 1 OR sqlc.arg(holds) = 'code' AND has_code = 1
    OR sqlc.arg(holds) = 'passkey' AND passkeys > 0)
  AND (CAST(sqlc.arg(kind) AS TEXT) = '' OR kind = sqlc.arg(kind))
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(lower(name || ' ' || slug || ' ' || username || ' ' || email || ' ' || sites || ' ' || apps), lower(sqlc.arg(q))) > 0)
  AND (CAST(sqlc.arg(app) AS TEXT) = '' OR EXISTS (SELECT 1 FROM json_each(stash_entries.apps) WHERE json_each.value IN (sqlc.arg(app), sqlc.arg(app) || '@0')))
  AND (lower(name) > lower(sqlc.arg(after_name)) OR (lower(name) = lower(sqlc.arg(after_name)) AND id > sqlc.arg(after_id)))
ORDER BY lower(name), id
LIMIT sqlc.arg(lim);

-- name: StashKindCounts :many
SELECT kind, COUNT(*) AS n FROM stash_entries WHERE own = 0 AND deleted_at = 0 AND joined_into = '' GROUP BY kind ORDER BY kind;

-- name: StashHeldCounts :one
SELECT COUNT(CASE WHEN has_password = 1 THEN 1 END) AS passwords, COUNT(CASE WHEN has_code = 1 THEN 1 END) AS codes,
  COUNT(CASE WHEN stash_entries.passkeys > 0 THEN 1 END) AS keyed
FROM stash_entries WHERE own = 0 AND deleted_at = 0 AND joined_into = '' AND kind = 'login';

-- name: StashListed :one
SELECT COUNT(*) FROM stash_entries WHERE own = 0 AND deleted_at = 0 AND joined_into = '';

-- name: StashCount :one
SELECT COUNT(*) FROM stash_entries;

-- name: StashUpdate :exec
UPDATE stash_entries SET name = ?, slug = ?, username = ?, email = ?, note = ?, sealed = ?, ref = ?, meta = ?, access = ?, sites = ?, apps = ?, devices = ?, has_password = ?, has_code = ?, by_kind = ?, by_name = ?, updated_at = ?, version = version + 1
WHERE id = ?;

-- name: StashAllowClients :exec
UPDATE stash_entries SET no_clients = 0 WHERE id = ?;

-- name: StashPasskeyAdd :exec
INSERT INTO stash_passkeys (id, entry_id, rp_id, username, sealed, created_at, last_used) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: StashCountPasskeys :exec
UPDATE stash_entries SET passkeys = (SELECT COUNT(*) FROM stash_passkeys WHERE stash_passkeys.entry_id = stash_entries.id) WHERE stash_entries.id = ?;

-- name: StashPasskeysOf :many
SELECT * FROM stash_passkeys WHERE entry_id = ? ORDER BY created_at, id;

-- name: StashPasskeyList :many
SELECT sqlc.embed(p), e.apps FROM stash_passkeys p JOIN stash_entries e ON e.id = p.entry_id
WHERE e.deleted_at = 0 AND e.joined_into = '' AND (CAST(sqlc.arg(rp_id) AS TEXT) = '' OR p.rp_id = sqlc.arg(rp_id)) ORDER BY p.created_at DESC, p.id LIMIT sqlc.arg(lim);

-- name: StashPasskeyUsed :execrows
UPDATE stash_passkeys SET last_used = ? WHERE stash_passkeys.id = ?
  AND EXISTS (SELECT 1 FROM stash_entries e WHERE e.id = stash_passkeys.entry_id AND e.deleted_at = 0);

-- name: StashPasskeyDelete :execrows
DELETE FROM stash_passkeys WHERE id = ? AND entry_id = ?;

-- name: StashPasskeyMark :exec
UPDATE stash_passkeys SET mark = ? WHERE id = ?;

-- name: StashTouch :exec
UPDATE stash_entries SET by_kind = ?, by_name = ?, updated_at = ?, version = version + 1 WHERE id = ?;

-- name: StashDelete :execrows
DELETE FROM stash_entries WHERE id = ?;

-- name: StashAddHistory :exec
INSERT INTO stash_history (entry_id, at, actor_kind, actor, change, summary, used, app, site) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: StashLastUse :one
SELECT * FROM stash_history WHERE entry_id = ? AND change = 'read' ORDER BY id DESC LIMIT 1;

-- name: StashCodeSkills :many
SELECT DISTINCT slug FROM skill_approvals WHERE EXISTS (SELECT 1 FROM json_each(skill_approvals.needs) WHERE json_each.value IN ('*', 'stash.otp:*', CAST(sqlc.arg(need) AS TEXT))) ORDER BY slug;

-- name: StashClear :execrows
DELETE FROM stash_entries WHERE own = 0;

-- name: StashHistory :many
SELECT * FROM stash_history WHERE entry_id = ? ORDER BY id DESC LIMIT ?;

-- name: StashHistoryCount :one
SELECT COUNT(*) FROM stash_history WHERE entry_id = ?;

-- name: StashReadsSince :one
SELECT COUNT(*) FROM stash_history
WHERE entry_id = ? AND actor_kind = ? AND actor = ? AND change = 'read' AND at > sqlc.arg(since) AND at <= sqlc.arg(until);

-- name: StashPruneHistory :exec
DELETE FROM stash_history WHERE stash_history.entry_id = ? AND stash_history.id < ?;

-- name: StashDeleted :many
SELECT id, kind, name, slug, username, email, ref, access, has_password, has_code, by_kind, by_name, created_at, updated_at, passkeys, deleted_at
FROM stash_entries WHERE own = 0 AND deleted_at > 0 AND joined_into = '' ORDER BY deleted_at DESC, id LIMIT ?;

-- name: StashSetDeleted :execrows
UPDATE stash_entries SET deleted_at = sqlc.arg(at) WHERE id = sqlc.arg(id) AND joined_into = '' AND (deleted_at = 0) = (sqlc.arg(at) > 0);

-- name: StashEmptySlots :exec
UPDATE stash_slots SET entry_id = NULL, updated_at = sqlc.arg(at) WHERE entry_id = CAST(sqlc.arg(id) AS TEXT);

-- name: StashOverdue :many
SELECT id FROM stash_entries WHERE deleted_at > 0 AND deleted_at < sqlc.arg(before) AND joined_into = '' LIMIT 500;

-- name: StashParts :many
SELECT id, kind, name, slug, username, email, ref, access, has_password, has_code, by_kind, by_name, created_at, updated_at, passkeys, gave
FROM stash_entries WHERE joined_into = ? ORDER BY created_at, id;

-- name: StashLogins :many
SELECT * FROM stash_entries WHERE kind = 'login' AND own = 0 AND deleted_at = 0 AND joined_into = '' ORDER BY id;

-- name: StashSetJoined :exec
UPDATE stash_entries SET joined_into = ?, gave = ? WHERE id = ?;

-- name: StashPasskeyMove :execrows
UPDATE stash_passkeys SET entry_id = sqlc.arg(into) WHERE id = sqlc.arg(id) AND entry_id = sqlc.arg(source);

-- name: StashAddCert :execrows
INSERT INTO stash_app_certs (entry_id, target, cert) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: StashDropCert :exec
DELETE FROM stash_app_certs WHERE entry_id = ? AND target = ?;

-- name: StashSlotsOf :many
SELECT key, profile FROM stash_slots WHERE entry_id = CAST(sqlc.arg(id) AS TEXT);

-- name: StashSetApart :exec
INSERT INTO stash_apart (a, b) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: StashUnsetApart :exec
DELETE FROM stash_apart WHERE a = ? AND b = ?;

-- name: StashApart :many
SELECT a, b FROM stash_apart;

-- name: StashTidied :one
SELECT COUNT(*) FROM stash_tidied;

-- name: StashSetTidied :exec
INSERT INTO stash_tidied (id, at, joined) VALUES (1, ?, ?) ON CONFLICT DO NOTHING;

-- name: StashDenyClients :exec
UPDATE stash_entries SET no_clients = 1 WHERE id = ?;

-- name: StashSetAccess :exec
UPDATE stash_entries SET access = ? WHERE id = ?;

-- name: StashCertsOf :many
SELECT target, cert FROM stash_app_certs WHERE entry_id = ?;

-- name: StashPinsOf :many
SELECT package, signers FROM signin_pins WHERE entry_id = ?;

-- name: StashAddPin :execrows
INSERT INTO signin_pins (entry_id, package, signers) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: StashDropPin :exec
DELETE FROM signin_pins WHERE entry_id = ? AND package = ?;

-- name: StashOfApps :many
SELECT id, apps, passkeys FROM stash_entries WHERE EXISTS (SELECT 1 FROM json_each(stash_entries.apps) WHERE json_each.value LIKE CAST(sqlc.arg(copies) AS TEXT));

-- name: StashSetApps :exec
UPDATE stash_entries SET apps = ?, updated_at = ?, version = version + 1 WHERE id = ?;

-- name: StashCertsForget :exec
DELETE FROM stash_app_certs WHERE target LIKE CAST(sqlc.arg(copies) AS TEXT);

-- name: StashSlotsForget :exec
DELETE FROM stash_slots WHERE profile = ?;

-- name: StashSlotsEmpty :exec
UPDATE stash_slots SET entry_id = NULL, updated_at = ? WHERE entry_id = ?;
