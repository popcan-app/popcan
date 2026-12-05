-- name: TelAccountInsert :exec
INSERT INTO tel_accounts (id, provider, name, account, secret_id, public_key, hook_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: TelAccountUpdate :exec
UPDATE tel_accounts SET name = ?, account = ?, secret_id = ?, public_key = ? WHERE id = ?;

-- name: TelAccountSetError :exec
UPDATE tel_accounts SET error = ?, checked_at = ? WHERE id = ?;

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

-- name: TelThreadUndo :exec
UPDATE tel_threads SET unread = MAX(unread - ?, 0) WHERE id = ?;

-- name: TelThreadByPeer :one
SELECT * FROM tel_threads WHERE line_id = ? AND peer = ?;

-- name: TelThreadList :many
SELECT * FROM tel_threads
WHERE (CAST(sqlc.arg(line) AS TEXT) = '' OR line_id = sqlc.arg(line))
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
SELECT CAST(COALESCE(SUM(unread), 0) AS INTEGER) FROM tel_threads;

-- name: TelThreadCount :one
SELECT COUNT(*) FROM tel_threads;

-- name: TelMessageInsert :execrows
INSERT INTO tel_messages (id, thread_id, direction, text, code, lure, remote_id, source, at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: TelMessages :many
SELECT * FROM (
  SELECT * FROM tel_messages WHERE thread_id = ? ORDER BY at DESC, seq DESC LIMIT ?
) ORDER BY at, seq;

-- name: TelMessageCount :one
SELECT COUNT(*) FROM tel_messages;

-- name: TelMessagePrune :exec
DELETE FROM tel_messages WHERE seq IN (SELECT seq FROM tel_messages ORDER BY seq ASC LIMIT ?);

-- name: TelCallInsert :execrows
INSERT INTO tel_calls (id, line_id, peer, direction, status, duration, remote_id, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: TelCallList :many
SELECT * FROM tel_calls ORDER BY at DESC, id DESC LIMIT ?;

-- name: TelBlock :exec
INSERT INTO tel_blocked (number, created_at) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: TelUnblock :exec
DELETE FROM tel_blocked WHERE number = ?;

-- name: TelIsBlocked :one
SELECT COUNT(*) FROM tel_blocked WHERE number = ?;

-- name: TelBlockedList :many
SELECT number FROM tel_blocked ORDER BY number LIMIT 1000;
