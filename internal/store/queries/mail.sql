-- name: MailAccountInsert :exec
INSERT INTO mail_accounts (id, name, address, kind, accent, imap, smtp, secret_id, smtp_secret_id, hook_provider, hook_id, hook_secret_id, display_name, signature, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: MailAccountUpdate :exec
UPDATE mail_accounts SET name = ?, address = ?, accent = ?, imap = ?, smtp = ?, secret_id = ?, smtp_secret_id = ?, hook_provider = ?, hook_secret_id = ?, display_name = ?, signature = ?, enabled = ?, updated_at = ?
WHERE id = ?;

-- name: MailAccountResetSync :exec
UPDATE mail_accounts SET uid_validity = 0, last_uid = 0, error = '' WHERE id = ?;

-- name: MailAccountSyncState :exec
UPDATE mail_accounts SET error = ?, synced_at = ?, uid_validity = ?, last_uid = ? WHERE id = ?;

-- name: MailAccountSetError :exec
UPDATE mail_accounts SET error = ?, synced_at = ? WHERE id = ?;

-- name: MailAccountGet :one
SELECT * FROM mail_accounts WHERE id = ?;

-- name: MailAccountByHook :one
SELECT * FROM mail_accounts WHERE hook_id = ? AND hook_id != '';

-- name: MailAccountList :many
SELECT * FROM mail_accounts ORDER BY created_at, id LIMIT 100;

-- name: MailAccountCount :one
SELECT COUNT(*) FROM mail_accounts;

-- name: MailAccountDelete :execrows
DELETE FROM mail_accounts WHERE id = ?;

-- name: MailMessageInsert :execrows
INSERT INTO mail_messages (id, account_id, folder, message_id, in_reply_to, refs, from_name, from_addr, reply_to, to_addrs, cc_addrs, subject, preview, body, html, attachments, code, lure, search, unread, source, raw, at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: MailMessageList :many
SELECT id, account_id, folder, from_name, from_addr, subject, preview, code, lure, unread, attachments, at
FROM mail_messages
WHERE (CAST(sqlc.arg(account) AS TEXT) = '' OR account_id = sqlc.arg(account))
  AND (CAST(sqlc.arg(folder) AS TEXT) = '' OR folder = sqlc.arg(folder))
  AND (CAST(sqlc.arg(codes) AS INTEGER) = 0 OR code != '')
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(search, sqlc.arg(q)) > 0)
  AND (at < sqlc.arg(before_at) OR (at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: MailMessageGet :one
SELECT id, account_id, folder, message_id, in_reply_to, refs, from_name, from_addr, reply_to, to_addrs, cc_addrs, subject, preview, body, html, attachments, code, lure, unread, source, raw IS NOT NULL AS has_raw, at
FROM mail_messages WHERE id = ?;

-- name: MailMessageRaw :one
SELECT raw FROM mail_messages WHERE id = ?;

-- name: MailMessageSetUnread :execrows
UPDATE mail_messages SET unread = ? WHERE id = ?;

-- name: MailMessageSetFolder :execrows
UPDATE mail_messages SET folder = ? WHERE id = ?;

-- name: MailMessageDelete :execrows
DELETE FROM mail_messages WHERE id = ?;

-- name: MailMessageCount :one
SELECT COUNT(*) FROM mail_messages;

-- name: MailMessagePrune :exec
DELETE FROM mail_messages WHERE id IN (
  SELECT id FROM mail_messages ORDER BY folder = 'trash' DESC, at ASC, id ASC LIMIT ?
);

-- name: MailUnreadByAccount :many
SELECT account_id, COUNT(*) AS unread FROM mail_messages WHERE folder = 'inbox' AND unread = 1 GROUP BY account_id ORDER BY account_id;

-- name: MailCodeCount :one
SELECT COUNT(*) FROM mail_messages WHERE folder = 'inbox' AND code != '';
