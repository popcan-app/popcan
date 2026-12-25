-- name: MailAccountInsert :exec
INSERT INTO mail_accounts (id, name, address, accent, imap, smtp, secret_id, smtp_secret_id, display_name, enabled, agents, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: MailAccountUpdate :exec
UPDATE mail_accounts SET name = ?, address = ?, accent = ?, imap = ?, smtp = ?, secret_id = ?, smtp_secret_id = ?, display_name = ?, enabled = ?, agents = ?, updated_at = ?
WHERE id = ?;

-- name: MailAccountsForAgents :many
SELECT id FROM mail_accounts WHERE agents = 'yes' ORDER BY id;

-- name: MailAccountSetAgents :execrows
UPDATE mail_accounts SET agents = ? WHERE id = ?;

-- name: MailAccountResetSync :exec
UPDATE mail_accounts SET error = '', junk_at = 0 WHERE id = ?;

-- name: MailFolderReset :exec
UPDATE mail_folders SET uid_validity = 0, last_uid = 0 WHERE account_id = ?;

-- name: MailAccountSetFormer :exec
UPDATE mail_accounts SET former = ? WHERE id = ?;

-- name: MailAccountSetJunk :exec
UPDATE mail_accounts SET junk_at = ? WHERE id = ?;

-- name: MailAccountSetError :exec
UPDATE mail_accounts SET error = ?, synced_at = ? WHERE id = ?;

-- name: MailAccountGet :one
SELECT * FROM mail_accounts WHERE id = ?;

-- name: MailAccountList :many
SELECT * FROM mail_accounts ORDER BY created_at, id LIMIT 100;

-- name: MailAccountCount :one
SELECT COUNT(*) FROM mail_accounts;

-- name: MailAccountDelete :execrows
DELETE FROM mail_accounts WHERE id = ?;

-- name: MailMessageInsert :execrows
INSERT INTO mail_messages (id, account_id, junk, message_id, refs, from_name, from_addr, reply_to, to_addrs, cc_addrs, subject, preview, body, attachments, code, lure, search, at, created_at, agent_search, link)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: MailMessageList :many
SELECT id, account_id, junk, from_name, from_addr, subject, preview, code, lure, attachments, at
FROM mail_messages
WHERE (CAST(sqlc.arg(account) AS TEXT) = '' OR account_id = sqlc.arg(account))
  AND (CAST(sqlc.arg(allowed) AS TEXT) = '' OR instr(sqlc.arg(allowed), ',' || account_id || ',') > 0)
  AND (CAST(sqlc.arg(codes) AS INTEGER) = 0 OR code != '')
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(CASE WHEN CAST(sqlc.arg(agent) AS INTEGER) = 1 THEN agent_search ELSE search END, sqlc.arg(q)) > 0)
  AND (CAST(sqlc.arg(since) AS INTEGER) = 0 OR created_at >= sqlc.arg(since))
  AND (at < sqlc.arg(before_at) OR (at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: MailMessageGet :one
SELECT id, account_id, junk, message_id, refs, from_name, from_addr, reply_to, to_addrs, cc_addrs, subject, preview, body, attachments, code, lure, at, created_at, link
FROM mail_messages WHERE id = ?;

-- name: MailMessageCount :one
SELECT COUNT(*) FROM mail_messages;

-- name: MailMessagePrune :exec
DELETE FROM mail_messages WHERE id IN (
  SELECT id FROM mail_messages ORDER BY junk DESC, at ASC, id ASC LIMIT ?
);

-- name: MailMessagesBefore :execrows
DELETE FROM mail_messages WHERE created_at < ?;

-- name: MailAccountAddresses :many
SELECT id, address FROM mail_accounts ORDER BY created_at, id LIMIT 100;

-- name: MailFolderList :many
SELECT * FROM mail_folders WHERE account_id = ? ORDER BY folder LIMIT 50;

-- name: MailFolderInsert :exec
INSERT INTO mail_folders (account_id, folder, junk) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET junk = excluded.junk;

-- name: MailFolderDelete :exec
DELETE FROM mail_folders WHERE account_id = ? AND folder = ?;

-- name: MailFolderCursor :exec
UPDATE mail_folders SET uid_validity = ?, last_uid = ? WHERE account_id = ? AND folder = ?;

-- name: MailFolderMissing :exec
UPDATE mail_folders SET missing = sqlc.arg(missing) WHERE account_id = sqlc.arg(account_id) AND folder = sqlc.arg(folder) AND missing != sqlc.arg(missing);

-- name: MailOutboxInsert :exec
INSERT INTO mail_outbox (id, account_id, draft, token_id, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'pending', ?, ?);

-- name: MailOutboxSetApproval :exec
UPDATE mail_outbox SET approval = ? WHERE id = ?;

-- name: MailOutboxGet :one
SELECT * FROM mail_outbox WHERE id = ?;

-- name: MailOutboxFinish :execrows
UPDATE mail_outbox SET status = ?, updated_at = ? WHERE id = ? AND status = 'pending';

-- name: MailOutboxPending :one
SELECT COUNT(*) FROM mail_outbox WHERE status = 'pending';

-- name: MailOutboxPrune :exec
DELETE FROM mail_outbox WHERE status != 'pending' AND updated_at < ?;

-- name: MailTokenName :one
SELECT name FROM api_tokens WHERE id = ?;

-- name: MailOutboxUntold :many
SELECT o.id, o.status, i.id AS item FROM mail_outbox o
JOIN inbox_items i ON i.id = o.approval
WHERE i.kind = 'approval' AND i.status = 'allowed' AND i.result = ''
ORDER BY o.updated_at, o.id;

-- name: MailOutboxSetStatus :exec
UPDATE mail_outbox SET status = ? WHERE id = ?;

-- name: MailOutboxPendingOf :one
SELECT COUNT(*) FROM mail_outbox WHERE status = 'pending' AND token_id = ?;
