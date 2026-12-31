-- name: InboxInsert :exec
INSERT INTO inbox_items (id, kind, source, sender, sender_key, task, device, device_id, ref, asker, grant_key, nonce, title, body, details, options, actions, thread, color, reply, status, created_at, expires_at, chat, skill, task_id, ask, push)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: InboxGet :one
SELECT * FROM inbox_items WHERE id = ?;

-- name: InboxList :many
SELECT * FROM inbox_items
WHERE done_at = 0
  AND (CAST(sqlc.arg(source) AS TEXT) = '' OR source = sqlc.arg(source))
  AND (CAST(sqlc.arg(needs) AS INTEGER) = 0 OR status = 'pending' OR (reply = 1 AND answered_at = 0))
  AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: InboxOpen :many
SELECT * FROM inbox_items WHERE done_at = 0 ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: InboxMarkRead :exec
UPDATE inbox_items SET read_at = ? WHERE id = ? AND read_at = 0;

-- name: InboxMarkAllRead :exec
UPDATE inbox_items SET read_at = ? WHERE read_at = 0 AND done_at = 0;

-- name: InboxMarkDone :execrows
UPDATE inbox_items SET done_at = ?, read_at = CASE WHEN read_at = 0 THEN ? ELSE read_at END WHERE id = ? AND done_at = 0;

-- name: InboxAnswer :execrows
UPDATE inbox_items SET status = sqlc.arg(status), answer = sqlc.arg(answer), answered_in = sqlc.arg(answered_in), answered_at = sqlc.arg(now), read_at = CASE WHEN read_at = 0 THEN sqlc.arg(now) ELSE read_at END
WHERE id = sqlc.arg(id) AND status = 'pending' AND nonce = sqlc.arg(nonce) AND (expires_at = 0 OR expires_at > sqlc.arg(now));

-- name: InboxAppendThread :exec
UPDATE inbox_items SET thread = ?, answer = ?, answered_at = ? WHERE id = ?;

-- name: InboxExpired :many
SELECT * FROM inbox_items WHERE status = 'pending' AND expires_at > 0 AND expires_at <= ? ORDER BY expires_at, id LIMIT ?;

-- name: InboxExpire :execrows
UPDATE inbox_items SET status = 'expired', answered_at = ? WHERE id = ? AND status = 'pending';

-- name: InboxCounts :one
SELECT
  (SELECT COUNT(*) FROM inbox_items WHERE read_at = 0 AND done_at = 0) AS unread,
  (SELECT COUNT(*) FROM inbox_items WHERE done_at = 0 AND (status = 'pending' OR (reply = 1 AND answered_at = 0))) AS needs,
  (SELECT COUNT(*) FROM inbox_items WHERE done_at = 0 AND status = 'pending') AS waiting;

-- name: InboxCount :one
SELECT COUNT(*) FROM inbox_items;

-- name: InboxPrune :exec
DELETE FROM inbox_items WHERE id IN (
  SELECT id FROM inbox_items WHERE status != 'pending' ORDER BY done_at = 0, created_at, id LIMIT ?
);

-- name: InboxMute :exec
INSERT INTO inbox_mutes (sender_key, sender, created_at) VALUES (?, ?, ?) ON CONFLICT (sender_key) DO NOTHING;

-- name: InboxUnmute :exec
DELETE FROM inbox_mutes WHERE sender_key = ?;

-- name: InboxMuted :one
SELECT COUNT(*) FROM inbox_mutes WHERE sender_key = ?;

-- name: InboxMutes :many
SELECT * FROM inbox_mutes ORDER BY created_at, sender_key LIMIT ?;

-- name: InboxDoneBySender :exec
UPDATE inbox_items SET done_at = ? WHERE sender_key = ? AND done_at = 0 AND status != 'pending';

-- name: InboxGrant :exec
INSERT INTO inbox_grants (grant_key, sender, title, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (grant_key) DO NOTHING;

-- name: InboxHasGrant :one
SELECT COUNT(*) FROM inbox_grants WHERE grant_key = ?;

-- name: InboxGrants :many
SELECT * FROM inbox_grants ORDER BY created_at, grant_key LIMIT ?;

-- name: InboxRevokeGrant :exec
DELETE FROM inbox_grants WHERE grant_key = ?;

-- name: InboxRevokeGrantsUnder :exec
DELETE FROM inbox_grants WHERE substr(grant_key, 1, length(CAST(sqlc.arg(prefix) AS TEXT))) = CAST(sqlc.arg(prefix) AS TEXT);

-- name: InboxMuteSender :exec
INSERT INTO inbox_mutes (sender_key, sender, created_at) VALUES (?, ?, ?) ON CONFLICT (sender_key) DO UPDATE SET sender = excluded.sender;

-- name: InboxMuteDevice :exec
INSERT INTO inbox_device_mutes (device_id, created_at) VALUES (?, ?) ON CONFLICT (device_id) DO NOTHING;

-- name: InboxUnmuteDevice :exec
DELETE FROM inbox_device_mutes WHERE device_id = ?;

-- name: InboxDeviceMuted :one
SELECT COUNT(*) FROM inbox_device_mutes WHERE device_id = ?;

-- name: InboxOpenNotification :one
SELECT * FROM inbox_items
WHERE kind = 'notification' AND device_id = ? AND ref = ? AND done_at = 0
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: InboxDoneNotificationSame :one
SELECT id FROM inbox_items
WHERE kind = 'notification' AND device_id = ? AND ref = ? AND done_at != 0 AND title = ? AND body = ?
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: InboxUpdateNotification :exec
UPDATE inbox_items
SET title = sqlc.arg(title), body = sqlc.arg(body), actions = sqlc.arg(actions), thread = sqlc.arg(thread), color = sqlc.arg(color),
    reply = sqlc.arg(reply), device = sqlc.arg(device),
    created_at = CASE WHEN CAST(sqlc.arg(reopen) AS INTEGER) = 1 THEN sqlc.arg(now) ELSE created_at END,
    read_at = CASE WHEN CAST(sqlc.arg(reopen) AS INTEGER) = 1 THEN 0 ELSE read_at END,
    answered_at = CASE WHEN CAST(sqlc.arg(reopen) AS INTEGER) = 1 THEN 0 ELSE answered_at END,
    push = CASE WHEN CAST(sqlc.arg(reopen) AS INTEGER) = 1 THEN sqlc.arg(push) ELSE push END,
    pushed = CASE WHEN CAST(sqlc.arg(reopen) AS INTEGER) = 1 THEN 0 ELSE pushed END,
    stale_at = 0
WHERE id = sqlc.arg(id);

-- name: InboxPendingForChat :many
SELECT * FROM inbox_items WHERE chat = ? AND status = 'pending' AND done_at = 0 ORDER BY created_at, id LIMIT ?;

-- name: InboxChatsWaiting :many
SELECT DISTINCT chat FROM inbox_items WHERE chat IN (sqlc.slice(chats)) AND status = 'pending' AND done_at = 0;

-- name: InboxSetChat :execrows
UPDATE inbox_items SET chat = ? WHERE id = ? AND chat = '';

-- name: InboxNotificationPresent :exec
UPDATE inbox_items SET stale_at = 0
WHERE kind = 'notification' AND device_id = ? AND ref = ? AND done_at = 0 AND stale_at != 0;

-- name: InboxNotificationGone :execrows
UPDATE inbox_items SET stale_at = sqlc.arg(now)
WHERE kind = 'notification' AND device_id = sqlc.arg(device_id) AND ref = sqlc.arg(ref) AND done_at = 0 AND stale_at = 0;

-- name: InboxOpenNotificationRefs :many
SELECT id, ref FROM inbox_items
WHERE kind = 'notification' AND device_id = ? AND done_at = 0 AND stale_at = 0 AND ref != ''
ORDER BY created_at DESC, id DESC
LIMIT ?;

-- name: InboxSetStale :exec
UPDATE inbox_items SET stale_at = ? WHERE id = ? AND stale_at = 0;

-- name: InboxRecentNotifications :many
SELECT * FROM inbox_items
WHERE kind = 'notification'
  AND (CAST(sqlc.arg(sender_key) AS TEXT) = '' OR sender_key = sqlc.arg(sender_key))
  AND (CAST(sqlc.arg(device_id) AS TEXT) = '' OR device_id = sqlc.arg(device_id))
  AND created_at >= sqlc.arg(since)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: NotificationSeen :one
SELECT hash, seen_at FROM notification_seen WHERE device_id = ? AND key = ?;

-- name: NotificationSeenPut :exec
INSERT INTO notification_seen (device_id, key, hash, seen_at) VALUES (?, ?, ?, ?)
ON CONFLICT (device_id, key) DO UPDATE SET hash = excluded.hash, seen_at = excluded.seen_at;

-- name: NotificationSeenPrune :execrows
DELETE FROM notification_seen WHERE seen_at < ?;

-- name: InboxLogOpen :one
SELECT * FROM inbox_items WHERE kind = 'info' AND source = 'system' AND ref = ? AND ref != '' AND done_at = 0 ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: InboxSenderOpen :one
SELECT * FROM inbox_items WHERE kind = ? AND sender_key = ? AND source = 'system' AND done_at = 0 ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: InboxSupportPut :exec
UPDATE inbox_items SET ref = sqlc.arg(ref), created_at = sqlc.arg(created_at), read_at = sqlc.arg(read_at),
  push = CASE WHEN CAST(sqlc.arg(came) AS INTEGER) = 1 THEN sqlc.arg(push) ELSE push END,
  pushed = CASE WHEN CAST(sqlc.arg(came) AS INTEGER) = 1 THEN 0 ELSE pushed END
WHERE id = sqlc.arg(id);

-- name: InboxLogAppend :exec
UPDATE inbox_items SET title = ?, body = ?, created_at = ? WHERE id = ?;

-- name: InboxExtend :execrows
UPDATE inbox_items SET expires_at = sqlc.arg(until) WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at > sqlc.arg(now) AND expires_at < sqlc.arg(until);

-- name: InboxDrop :execrows
UPDATE inbox_items SET status = 'expired', answered_at = sqlc.arg(now) WHERE asker = sqlc.arg(asker) AND ref = sqlc.arg(ref) AND status = 'pending';

-- name: InboxPendingWork :many
SELECT DISTINCT chat, task_id FROM inbox_items WHERE status = 'pending' AND done_at = 0 AND (chat <> '' OR task_id <> '') LIMIT 500;

-- name: InboxUnmuteCopies :exec
DELETE FROM inbox_mutes WHERE sender_key LIKE CAST(sqlc.arg(copies) AS TEXT);

-- name: InboxResult :execrows
UPDATE inbox_items SET result = sqlc.arg(result) WHERE id = sqlc.arg(id) AND status <> 'pending';

-- name: InboxPendingRef :many
SELECT * FROM inbox_items WHERE asker = ? AND ref = ? AND status = 'pending' LIMIT 20;

-- name: InboxAsked :one
SELECT COUNT(*) FROM inbox_items WHERE asker = ? AND ref = ?;

-- name: InboxEventsGone :exec
DELETE FROM inbox_items WHERE asker = 'event'
  AND ((substr(ref, 1, 3) = 'tc_' AND NOT EXISTS (SELECT 1 FROM tel_calls c WHERE c.id = inbox_items.ref))
    OR (substr(ref, 1, 3) = 'tt_' AND NOT EXISTS (SELECT 1 FROM tel_threads t WHERE t.id = inbox_items.ref))
    OR (substr(ref, 1, 3) = 'mo_' AND NOT EXISTS (SELECT 1 FROM mail_outbox m WHERE m.id = inbox_items.ref)));

-- name: InboxEventsSeen :exec
UPDATE inbox_items SET done_at = sqlc.arg(now), read_at = CASE WHEN read_at = 0 THEN sqlc.arg(now) ELSE read_at END
WHERE asker = 'event' AND done_at = 0
  AND (ref = sqlc.arg(seen)
    OR EXISTS (SELECT 1 FROM tel_calls c WHERE c.id = inbox_items.ref AND c.seen = 1)
    OR (substr(ref, 1, 3) = 'tt_' AND NOT EXISTS (SELECT 1 FROM tel_messages m WHERE m.thread_id = inbox_items.ref AND m.direction = 'out' AND m.status != '')));

-- name: InboxPendingOf :many
SELECT * FROM inbox_items WHERE asker = sqlc.arg(asker) AND (CAST(sqlc.arg(ref) AS TEXT) = '' OR ref = sqlc.arg(ref)) AND status = 'pending' LIMIT 500;

-- name: InboxLineGone :exec
UPDATE inbox_items SET status = 'expired', answered_in = sqlc.arg(answered_in), answered_at = sqlc.arg(now), result = sqlc.arg(result)
WHERE kind = 'approval' AND status = 'pending' AND asker IN ('numbers', 'asks') AND substr(title, 1, length(CAST(sqlc.arg(title) AS TEXT))) = CAST(sqlc.arg(title) AS TEXT)
  AND substr(details, 1, 5) = 'From ' AND substr(details, length(details) - length(CAST(sqlc.arg(line) AS TEXT)) + 1) = CAST(sqlc.arg(line) AS TEXT);

-- name: InboxForgetSMS :exec
UPDATE inbox_items SET body = '', details = details || CAST(sqlc.arg(note) AS TEXT)
WHERE kind = 'approval' AND status != 'pending' AND asker IN ('numbers', 'asks') AND body != ''
  AND (title = CAST(sqlc.arg(title) AS TEXT) OR CAST(sqlc.arg(anyone) AS INTEGER) = 1 AND substr(title, 1, length(CAST(sqlc.arg(title) AS TEXT))) = CAST(sqlc.arg(title) AS TEXT))
  AND substr(details, 1, 5) = 'From ' AND substr(details, length(details) - length(CAST(sqlc.arg(line) AS TEXT)) + 1) = CAST(sqlc.arg(line) AS TEXT);

-- name: InboxMailboxGone :exec
UPDATE inbox_items SET status = 'expired', answered_in = sqlc.arg(answered_in), answered_at = sqlc.arg(now), result = sqlc.arg(result)
WHERE kind = 'approval' AND status = 'pending' AND asker IN ('mail', 'asks') AND substr(details, 1, length(CAST(sqlc.arg(sender) AS TEXT))) = CAST(sqlc.arg(sender) AS TEXT);

-- name: InboxForgetMail :exec
UPDATE inbox_items SET details = substr(details, 1, instr(details, char(10) || 'Subject: ') - 1) || CAST(sqlc.arg(note) AS TEXT)
WHERE kind = 'approval' AND status != 'pending' AND asker IN ('mail', 'asks') AND substr(details, 1, length(CAST(sqlc.arg(sender) AS TEXT))) = CAST(sqlc.arg(sender) AS TEXT)
  AND instr(details, char(10) || 'Subject: ') > 0;
