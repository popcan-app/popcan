-- name: TelAccountInsert :exec
INSERT INTO tel_accounts (id, provider, name, account, secret_id, public_key, hook_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: TelAccountUpdate :exec
UPDATE tel_accounts SET name = ?, account = ?, secret_id = ?, public_key = ? WHERE id = ?;

-- name: TelAccountSetError :exec
UPDATE tel_accounts SET error = ?, checked_at = ? WHERE id = ?;

-- name: TelAccountHooked :exec
UPDATE tel_accounts SET hook_at = sqlc.arg(at) WHERE id = sqlc.arg(id) AND hook_at < sqlc.arg(at) - 3600;

-- name: TelAccountGet :one
SELECT * FROM tel_accounts WHERE id = ?;

-- name: TelAccountByHook :one
SELECT * FROM tel_accounts WHERE hook_id = ?;

-- name: TelAccountList :many
SELECT * FROM tel_accounts ORDER BY created_at, id LIMIT 50;

-- name: TelAccountCount :one
SELECT COUNT(*) FROM tel_accounts;

-- name: TelAccountDelete :execrows
DELETE FROM tel_accounts WHERE id = ?;

-- name: TelLineUpsert :exec
INSERT INTO tel_lines (id, account_id, number, remote_id, label, accent, caps, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (account_id, number) DO UPDATE SET remote_id = excluded.remote_id, caps = excluded.caps;

-- name: TelLineUpdate :execrows
UPDATE tel_lines SET label = ?, accent = ?, enabled = ? WHERE id = ?;

-- name: TelLineSetPolled :exec
UPDATE tel_lines SET polled_at = ? WHERE id = ?;

-- name: TelLineGet :one
SELECT * FROM tel_lines WHERE id = ?;

-- name: TelLineByNumber :many
SELECT * FROM tel_lines WHERE account_id = ? AND number = ?;

-- name: TelLineList :many
SELECT * FROM tel_lines ORDER BY created_at, id LIMIT 200;

-- name: TelLineCount :one
SELECT COUNT(*) FROM tel_lines;

-- name: TelThreadUpsert :one
INSERT INTO tel_threads (id, line_id, peer, last_text, last_dir, last_at, unread, has_code, lure)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (line_id, peer) DO UPDATE SET
  last_text = CASE WHEN excluded.last_at >= tel_threads.last_at THEN excluded.last_text ELSE tel_threads.last_text END,
  last_dir = CASE WHEN excluded.last_at >= tel_threads.last_at THEN excluded.last_dir ELSE tel_threads.last_dir END,
  last_at = MAX(tel_threads.last_at, excluded.last_at),
  unread = tel_threads.unread + excluded.unread,
  has_code = MAX(tel_threads.has_code, excluded.has_code),
  lure = MAX(tel_threads.lure, excluded.lure)
RETURNING id;

-- name: TelThreadForBlocked :one
INSERT INTO tel_threads (id, line_id, peer, last_at) VALUES (?, ?, ?, 0)
ON CONFLICT (line_id, peer) DO UPDATE SET last_at = tel_threads.last_at RETURNING id;

-- name: TelThreadUndo :exec
UPDATE tel_threads SET unread = MAX(unread - ?, 0) WHERE id = ?;

-- name: TelThreadByPeer :one
SELECT * FROM tel_threads WHERE line_id = ? AND peer = ?;

-- name: TelThreadList :many
SELECT * FROM tel_threads
WHERE last_at > 0 AND (CAST(sqlc.arg(line) AS TEXT) = '' OR line_id = sqlc.arg(line))
  AND (last_at < sqlc.arg(before_at) OR (last_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY last_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: TelThreadGet :one
SELECT * FROM tel_threads WHERE id = ?;

-- name: TelThreadSetUnread :execrows
UPDATE tel_threads SET unread = ? WHERE id = ?;

-- name: TelThreadDelete :execrows
DELETE FROM tel_threads WHERE id = ?;

-- name: TelUnread :one
SELECT CAST(COALESCE(SUM(unread), 0) AS INTEGER) FROM tel_threads WHERE unread > 0;

-- name: TelThreadCount :one
SELECT COUNT(*) FROM tel_threads WHERE last_at > 0;

-- name: TelMessageInsert :execrows
INSERT INTO tel_messages (id, thread_id, direction, text, code, lure, remote_id, source, at, created_at, blocked_reason, status, folded, parts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: TelMessages :many
SELECT * FROM (
  SELECT * FROM tel_messages WHERE thread_id = sqlc.arg(thread_id)
    AND (CAST(sqlc.arg(refused) AS INTEGER) = 1 OR blocked_reason != 'blocked') ORDER BY at DESC, seq DESC LIMIT sqlc.arg(lim)
) ORDER BY at, seq;

-- name: TelMessageOnLine :one
SELECT m.direction, m.status, t.line_id, t.peer FROM tel_messages m JOIN tel_threads t ON t.id = m.thread_id WHERE m.id = ?;

-- name: TelMessageDelete :exec
DELETE FROM tel_messages WHERE id = ?;

-- name: TelBlockedPrune :exec
DELETE FROM tel_messages WHERE seq IN (
  SELECT seq FROM tel_messages WHERE blocked_reason != '' ORDER BY seq DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: TelMessageCount :one
SELECT COUNT(*) FROM tel_messages;

-- name: TelMessagePrune :exec
DELETE FROM tel_messages WHERE seq IN (SELECT seq FROM tel_messages ORDER BY seq ASC LIMIT ?);

-- name: TelCallInsert :execrows
INSERT INTO tel_calls (id, line_id, peer, direction, status, duration, remote_id, at, seen) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: TelCallList :many
SELECT * FROM tel_calls WHERE CAST(sqlc.arg(waited) AS INTEGER) = 1 OR wait = '' ORDER BY at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: TelBlock :exec
INSERT INTO tel_blocked (number, created_at) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: TelUnblock :exec
DELETE FROM tel_blocked WHERE number = ?;

-- name: TelIsBlocked :one
SELECT COUNT(*) FROM tel_blocked WHERE number = ?;

-- name: TelBlockedList :many
SELECT number FROM tel_blocked ORDER BY number LIMIT 1000;

-- name: TelLineSetSMS :execrows
UPDATE tel_lines SET sms = ? WHERE id = ?;

-- name: TelLineDelete :execrows
DELETE FROM tel_lines WHERE id = ?;

-- name: TelUnlink :exec
INSERT INTO tel_unlinked (account_id, number, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: TelUnlinked :many
SELECT number FROM tel_unlinked WHERE account_id = ? ORDER BY number LIMIT 1000;

-- name: TelAccountSetBalance :exec
UPDATE tel_accounts SET balance = ?, balance_currency = ?, month_spend = ?, spend_currency = ?, balance_at = ? WHERE id = ?;

-- name: TelAccountSetCallsAt :exec
UPDATE tel_accounts SET calls_at = ? WHERE id = ?;

-- name: TelSpendReserve :exec
INSERT INTO tel_spend (id, account_id, line_id, at, cost, currency, estimated) VALUES (?, ?, ?, ?, ?, ?, 1);

-- name: TelSpendSettle :exec
UPDATE tel_spend SET cost = ?, currency = ?, estimated = ?, remote_id = ? WHERE id = ?;

-- name: TelSpendCancel :exec
DELETE FROM tel_spend WHERE id = ?;

-- name: TelSpendByAccount :many
SELECT account_id, currency, CAST(COALESCE(SUM(cost), 0) AS INTEGER) AS cost, COUNT(*) AS sent
FROM tel_spend WHERE at >= sqlc.arg(since)
GROUP BY account_id, currency
ORDER BY account_id, currency;

-- name: TelSpendByLine :many
SELECT line_id, currency, CAST(COALESCE(SUM(cost), 0) AS INTEGER) AS cost, COUNT(*) AS sent
FROM tel_spend WHERE at >= sqlc.arg(since)
GROUP BY line_id, currency
ORDER BY line_id, currency;

-- name: TelSpendTopPrice :one
SELECT currency, cost FROM tel_spend
WHERE account_id = sqlc.arg(account_id) AND estimated = 0 AND currency != '' AND at >= sqlc.arg(since)
ORDER BY cost DESC, id
LIMIT 1;

-- name: TelSpendUnpriced :many
SELECT * FROM tel_spend
WHERE estimated = 1 AND remote_id != '' AND at >= sqlc.arg(since)
ORDER BY at, id
LIMIT sqlc.arg(lim);

-- name: TelSpendPrice :exec
UPDATE tel_spend SET cost = ?, currency = ?, estimated = 0 WHERE id = ? AND estimated = 1;

-- name: TelSpendSweep :exec
DELETE FROM tel_spend WHERE at < ?;

-- name: TelPendingCountByToken :one
SELECT COUNT(*) FROM tel_pending WHERE token_id = ?;

-- name: TelHasOutgoing :one
SELECT COUNT(*) FROM tel_messages m JOIN tel_threads t ON t.id = m.thread_id
WHERE t.peer = ? AND m.direction = 'out' AND m.status != 'failed';

-- name: TelContactPhones :many
SELECT name, phones FROM contacts WHERE phones != '[]' ORDER BY id LIMIT 5000;

-- name: TelPendingInsert :exec
INSERT INTO tel_pending (id, line_id, peer, text, token_id, created_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: TelPendingGet :one
SELECT * FROM tel_pending WHERE id = ?;

-- name: TelPendingUntold :many
SELECT sqlc.embed(p), i.id AS item FROM tel_pending p
JOIN inbox_items i ON i.id = p.id OR i.asker = 'numbers' AND i.ref = p.id
WHERE i.kind = 'approval' AND i.status = 'allowed' AND i.result = ''
ORDER BY p.created_at, p.id;

-- name: TelPendingDelete :exec
DELETE FROM tel_pending WHERE id = ?;

-- name: TelPendingCount :one
SELECT COUNT(*) FROM tel_pending;

-- name: TelPendingPrune :exec
DELETE FROM tel_pending WHERE created_at < ?;

-- name: TelSpendGet :one
SELECT * FROM tel_spend WHERE id = ?;
