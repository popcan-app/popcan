-- name: MailAccountInsert :exec
INSERT INTO mail_accounts (id, name, address, kind, accent, imap, smtp, secret_id, smtp_secret_id, hook_provider, hook_id, hook_secret_id, display_name, signature, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: MailAccountUpdate :exec
UPDATE mail_accounts SET name = ?, address = ?, accent = ?, imap = ?, smtp = ?, secret_id = ?, smtp_secret_id = ?, hook_provider = ?, hook_secret_id = ?, display_name = ?, signature = ?, enabled = ?, updated_at = ?
WHERE id = ?;

-- name: MailAccountResetSync :exec
UPDATE mail_accounts SET uid_validity = 0, last_uid = 0, error = '', junk_at = MIN(junk_at, 0) WHERE id = ?;

-- name: MailAccountSyncState :exec
UPDATE mail_accounts SET error = ?, synced_at = ?, uid_validity = ?, last_uid = ? WHERE id = ?;

-- name: MailAccountSetJunk :exec
UPDATE mail_accounts SET junk_at = ? WHERE id = ?;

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
INSERT INTO mail_messages (id, account_id, folder, message_id, in_reply_to, refs, from_name, from_addr, reply_to, to_addrs, cc_addrs, subject, preview, body, html, attachments, code, lure, search, unread, source, raw, at, created_at, alias_id, leak, receipt, images, agent_search)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: MailMessageList :many
SELECT id, account_id, folder, from_name, from_addr, subject, preview, code, lure, unread, attachments, at, alias_id, leak, receipt
FROM mail_messages
WHERE (CAST(sqlc.arg(account) AS TEXT) = '' OR account_id = sqlc.arg(account))
  AND (CAST(sqlc.arg(allowed) AS TEXT) = '' OR instr(sqlc.arg(allowed), ',' || account_id || ',') > 0)
  AND (CAST(sqlc.arg(folder) AS TEXT) = '' OR folder = sqlc.arg(folder))
  AND (CAST(sqlc.arg(alias) AS TEXT) = '' OR alias_id = sqlc.arg(alias))
  AND (CAST(sqlc.arg(codes) AS INTEGER) = 0 OR code != '')
  AND (CAST(sqlc.arg(limited) AS INTEGER) = 0 OR code != '' OR receipt = 1)
  AND (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(CASE WHEN CAST(sqlc.arg(agent) AS INTEGER) = 1 THEN agent_search ELSE search END, sqlc.arg(q)) > 0)
  AND (CAST(sqlc.arg(since) AS INTEGER) = 0 OR created_at >= sqlc.arg(since))
  AND (at < sqlc.arg(before_at) OR (at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: MailMessageGet :one
SELECT id, account_id, folder, message_id, in_reply_to, refs, from_name, from_addr, reply_to, to_addrs, cc_addrs, subject, preview, body, html, attachments, code, lure, unread, source, raw IS NOT NULL AS has_raw, at, created_at, alias_id, leak, receipt, images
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

-- name: MailMessagesBefore :execrows
DELETE FROM mail_messages WHERE at < ?;

-- name: MailMessageSetAccount :exec
UPDATE mail_messages SET account_id = ? WHERE id = ?;

-- name: MailAccountSetSendAs :exec
UPDATE mail_accounts SET display_name = ?, signature = ?, send_as = ?, updated_at = ? WHERE id = ?;

-- name: MailAccountAddresses :many
SELECT id, address, kind, send_as, enabled FROM mail_accounts ORDER BY created_at, id LIMIT 100;

-- name: MailFolderList :many
SELECT * FROM mail_folders WHERE account_id = ? ORDER BY folder LIMIT 50;

-- name: MailFolderInsert :exec
INSERT INTO mail_folders (account_id, folder, target) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET target = excluded.target;

-- name: MailFolderDelete :exec
DELETE FROM mail_folders WHERE account_id = ? AND folder = ?;

-- name: MailFolderCursor :exec
UPDATE mail_folders SET uid_validity = ?, last_uid = ? WHERE account_id = ? AND folder = ?;

-- name: MailFolderMissing :exec
UPDATE mail_folders SET missing = sqlc.arg(missing) WHERE account_id = sqlc.arg(account_id) AND folder = sqlc.arg(folder) AND missing != sqlc.arg(missing);

-- name: MailFolderReset :exec
UPDATE mail_folders SET uid_validity = 0, last_uid = 0 WHERE account_id = ?;

-- name: MailFolderCount :one
SELECT COUNT(*) FROM mail_folders WHERE account_id = ?;

-- name: MailAliasInsert :exec
INSERT INTO mail_aliases (id, address, site, site_domain, note, creator, creator_kind, enabled, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?);

-- name: MailAliasGet :one
SELECT * FROM mail_aliases WHERE id = ?;

-- name: MailAliasByAddress :one
SELECT * FROM mail_aliases WHERE address = ?;

-- name: MailAliasList :many
SELECT * FROM mail_aliases ORDER BY created_at DESC, id DESC LIMIT 1000;

-- name: MailAliasCount :one
SELECT COUNT(*) FROM mail_aliases;

-- name: MailAliasSetEnabled :execrows
UPDATE mail_aliases SET enabled = ? WHERE id = ?;

-- name: MailAliasSetNote :execrows
UPDATE mail_aliases SET note = ? WHERE id = ?;

-- name: MailAliasSetSiteDomain :exec
UPDATE mail_aliases SET site_domain = ? WHERE id = ? AND site_domain = '';

-- name: MailAliasDelete :execrows
DELETE FROM mail_aliases WHERE id = ?;

-- name: MailAliasHit :exec
UPDATE mail_aliases SET mails = mails + 1, last_at = ? WHERE id = ?;

-- name: MailAliasBlockedHit :exec
UPDATE mail_aliases SET blocked = blocked + 1, last_at = ? WHERE id = ?;

-- name: MailAliasSenderHit :exec
INSERT INTO mail_alias_senders (alias_id, domain, mails) VALUES (?, ?, 1)
ON CONFLICT DO UPDATE SET mails = mails + 1;

-- name: MailAliasSenderCount :one
SELECT COUNT(*) FROM mail_alias_senders WHERE alias_id = ?;

-- name: MailAliasLeaks :many
SELECT alias_id, COUNT(*) AS senders FROM mail_alias_senders GROUP BY alias_id ORDER BY alias_id LIMIT 1000;

-- name: MailAliasRecentSenders :many
SELECT from_addr, COUNT(*) AS mails FROM mail_messages WHERE alias_id = ? AND from_addr != '' GROUP BY from_addr ORDER BY mails DESC, from_addr LIMIT 20;

-- name: MailBlockedInsert :exec
INSERT INTO mail_blocked (sender, created_at) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: MailBlockedDelete :execrows
DELETE FROM mail_blocked WHERE sender = ?;

-- name: MailBlockedList :many
SELECT * FROM mail_blocked ORDER BY created_at DESC, sender LIMIT 1000;

-- name: MailBlockedCount :one
SELECT COUNT(*) FROM mail_blocked;

-- name: MailBlockedMatch :one
SELECT sender FROM mail_blocked WHERE sender = sqlc.arg(addr) OR sender = sqlc.arg(domain) LIMIT 1;

-- name: MailBlockedHit :exec
UPDATE mail_blocked SET hits = hits + 1 WHERE sender = ?;

-- name: MailDropHit :exec
INSERT INTO mail_drops (day, blocked) VALUES (?, 1) ON CONFLICT DO UPDATE SET blocked = blocked + 1;

-- name: MailDropsSince :one
SELECT CAST(COALESCE(SUM(blocked), 0) AS INTEGER) FROM mail_drops WHERE day >= ?;

-- name: MailDropsPrune :exec
DELETE FROM mail_drops WHERE day < ?;

-- name: MailOutboxInsert :exec
INSERT INTO mail_outbox (id, account_id, draft, token_id, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'pending', ?, ?);

-- name: MailOutboxSetApproval :exec
UPDATE mail_outbox SET approval = ? WHERE id = ?;

-- name: MailOutboxGet :one
SELECT * FROM mail_outbox WHERE id = ?;

-- name: MailOutboxFinish :execrows
UPDATE mail_outbox SET status = ?, sent_id = ?, updated_at = ? WHERE id = ? AND status = 'pending';

-- name: MailOutboxPending :one
SELECT COUNT(*) FROM mail_outbox WHERE status = 'pending';

-- name: MailOutboxPrune :exec
DELETE FROM mail_outbox WHERE status != 'pending' AND updated_at < ?;

-- name: MailContactKnown :one
SELECT COUNT(*) FROM contacts WHERE instr(lower(emails), sqlc.arg(quoted)) > 0;

-- name: MailTokenName :one
SELECT name FROM api_tokens WHERE id = ?;

-- name: MailOutboxSetStatus :exec
UPDATE mail_outbox SET status = ? WHERE id = ?;

-- name: MailOutboxSetSent :exec
UPDATE mail_outbox SET sent_id = ? WHERE id = ?;
