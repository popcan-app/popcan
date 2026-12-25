-- name: SignInInsert :exec
INSERT INTO signin_requests (id, caller, who, chat, run, app, site, label, signers, reason, fields, asked, sources, reference, reader, unattended, changed, status, public_key, sealed_key, nonce, item, created_at, expires_at, closed_at, slot)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: SignInGet :one
SELECT * FROM signin_requests WHERE id = ?;

-- name: SignInPending :many
SELECT * FROM signin_requests WHERE caller = ? AND status = 'pending' AND expires_at > ? ORDER BY created_at DESC, id DESC LIMIT 50;

-- name: SignInClose :execrows
UPDATE signin_requests SET status = sqlc.arg(status), sources = sqlc.arg(sources), reference = sqlc.arg(reference), closed_at = sqlc.arg(now), sealed_key = x'', nonce = ''
WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at > sqlc.arg(live_after);

-- name: SignInTold :execrows
UPDATE signin_requests SET told = 1 WHERE id = ? AND told = 0;

-- name: SignInGrants :many
SELECT * FROM signin_requests WHERE caller = ? AND reference = ? AND status = 'answered' AND closed_at > ? ORDER BY closed_at DESC, created_at DESC, id DESC LIMIT 20;

-- name: SignInAnswered :many
SELECT * FROM signin_requests WHERE status = 'answered' AND closed_at > ? ORDER BY closed_at DESC LIMIT 2000;

-- name: SignInWaitingChat :one
SELECT COUNT(*) FROM signin_requests WHERE chat = ? AND unattended = 1 AND status = 'pending' AND expires_at > ?;

-- name: SignInOverdue :many
SELECT id FROM signin_requests WHERE status = 'pending' AND expires_at <= ? LIMIT 200;

-- name: SignInPrune :exec
DELETE FROM signin_requests WHERE status != 'pending' AND closed_at < ?;

-- name: SignInAfter :one
SELECT * FROM signin_requests WHERE caller = sqlc.arg(caller) AND run = sqlc.arg(run) AND app = sqlc.arg(app) AND site = sqlc.arg(site) AND fields = sqlc.arg(fields) AND slot = sqlc.arg(slot)
AND status IN ('answered', 'denied') AND closed_at > sqlc.arg(since) ORDER BY closed_at DESC, id DESC LIMIT 1;

-- name: SignInAdopt :exec
UPDATE signin_requests SET run = sqlc.arg(run), told = 1 WHERE id = sqlc.arg(id);

-- name: SignInOfRun :many
SELECT * FROM signin_requests WHERE run = ? ORDER BY created_at DESC, id DESC LIMIT 20;

-- name: SignInPin :one
SELECT signers FROM signin_pins WHERE entry_id = ? AND package = ?;

-- name: SignInSetPin :exec
INSERT INTO signin_pins (entry_id, package, signers) VALUES (?, ?, ?) ON CONFLICT (entry_id, package) DO UPDATE SET signers = excluded.signers;

-- name: StashBound :many
SELECT * FROM stash_entries
WHERE kind = 'login' AND own = 0 AND deleted_at = 0 AND joined_into = ''
  AND ((CAST(sqlc.arg(app) AS TEXT) != '' AND EXISTS (SELECT 1 FROM json_each(stash_entries.apps) WHERE json_each.value IN (sqlc.arg(app), sqlc.arg(app) || '@0')))
    OR (CAST(sqlc.arg(site) AS TEXT) != '' AND EXISTS (SELECT 1 FROM json_each(stash_entries.sites) WHERE lower(json_each.value) = sqlc.arg(site))))
ORDER BY updated_at DESC, id LIMIT 50;

-- name: InboxClose :execrows
UPDATE inbox_items SET status = sqlc.arg(status), answer = sqlc.arg(answer), answered_in = sqlc.arg(answered_in), answered_at = sqlc.arg(now), read_at = CASE WHEN read_at = 0 THEN sqlc.arg(now) ELSE read_at END
WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: RunContinued :execrows
UPDATE runs SET status = sqlc.arg(status), error = sqlc.arg(error), continued_as = sqlc.arg(continued_as) WHERE id = sqlc.arg(id) AND status = 'waiting';

-- name: SignInSettle :exec
UPDATE signin_requests SET sources = ?, reference = ? WHERE id = ?;

-- name: SignInAgreed :one
SELECT COUNT(*) FROM signin_requests WHERE caller = sqlc.arg(caller) AND chat = sqlc.arg(chat) AND app = sqlc.arg(app) AND site = sqlc.arg(site)
AND status = 'answered' AND by_owner = 0 AND asked != '[]' AND asked != 'null' AND reference LIKE 'stash:%' AND closed_at > sqlc.arg(since);

-- name: SignInByOwner :execrows
UPDATE signin_requests SET by_owner = 1, expires_at = MAX(expires_at, sqlc.arg(until)) WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at > sqlc.arg(now);

-- name: SignInOwnDone :exec
UPDATE signin_requests SET by_owner = ? WHERE id = ?;

-- name: SignInForget :exec
UPDATE signin_requests SET caller = '' WHERE status != 'pending' AND app LIKE CAST(sqlc.arg(copies) AS TEXT);

-- name: SignInOpen :many
SELECT * FROM signin_requests WHERE status = 'pending' ORDER BY created_at, id LIMIT 500;
