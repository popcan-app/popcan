-- name: InsertAgentChat :exec
INSERT INTO agent_chats (id, title, source, task_id, device, token_id, client, status, created_at, updated_at, event, title_by, app) VALUES (?, ?, ?, ?, ?, ?, ?, 'idle', ?, ?, ?, ?, ?);

-- name: GetAgentChat :one
SELECT * FROM agent_chats WHERE id = ?;

-- name: ListAgentChats :many
SELECT * FROM agent_chats ORDER BY updated_at DESC, id DESC LIMIT ?;

-- name: ListAgentChatsBefore :many
SELECT * FROM agent_chats WHERE updated_at <= sqlc.arg(at) AND (updated_at < sqlc.arg(at) OR id < CAST(sqlc.arg(id) AS TEXT))
ORDER BY updated_at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: CountAgentChats :one
SELECT COUNT(*) FROM agent_chats;

-- name: OldestAgentChat :one
SELECT id FROM agent_chats WHERE status != 'running' ORDER BY updated_at, id LIMIT 1;

-- name: ListAgentChatsOfToken :many
SELECT * FROM agent_chats WHERE token_id = ? ORDER BY updated_at DESC, id DESC LIMIT ?;

-- name: CountAgentChatsOfToken :one
SELECT COUNT(*) FROM agent_chats WHERE token_id = ?;

-- name: OldestAgentChatOfToken :one
SELECT id FROM agent_chats WHERE token_id = ? AND status != 'running' ORDER BY updated_at, id LIMIT 1;

-- name: DeleteAgentChat :execrows
DELETE FROM agent_chats WHERE id = ?;

-- name: SetAgentChatStatus :exec
UPDATE agent_chats SET status = ?, error = ?, updated_at = ?, goes_on = 0 WHERE id = ?;

-- name: SetAgentChatByHand :exec
UPDATE agent_chats SET by_hand = ? WHERE id = ?;

-- name: AddAgentChatUsage :exec
UPDATE agent_chats SET input_tokens = input_tokens + ?, output_tokens = output_tokens + ?, cached_tokens = cached_tokens + ?, updated_at = ? WHERE id = ?;

-- name: CutRunningAgentChats :exec
UPDATE agent_chats SET status = 'failed', error = 'interrupted by a restart', goes_on = 1 WHERE status = 'running';

-- name: CutAgentChat :exec
UPDATE agent_chats SET status = 'failed', error = 'interrupted by a restart', goes_on = 1, updated_at = ? WHERE id = ?;

-- name: ListCutAgentChats :many
SELECT * FROM agent_chats WHERE goes_on = 1 ORDER BY updated_at, id;

-- name: RestAgentChat :execrows
UPDATE agent_chats SET goes_on = 0 WHERE id = ? AND goes_on = 1;

-- name: SetAgentChatWentOn :execrows
UPDATE agent_chats SET goes_on = 0, went_on_at = ? WHERE id = ? AND goes_on = 1;

-- name: CountNewerAgentChatsOfTask :one
SELECT COUNT(*) FROM agent_chats AS c WHERE c.task_id = sqlc.arg(task) AND c.source = 'task'
  AND c.rowid > (SELECT o.rowid FROM agent_chats AS o WHERE o.id = sqlc.arg(id));

-- name: InsertAgentMessage :exec
INSERT INTO agent_messages (chat_id, role, content, created_at) VALUES (?, ?, ?, ?);

-- name: AddAgentChatBytes :exec
UPDATE agent_chats SET bytes = bytes + ? WHERE id = ?;

-- name: ListAgentMessages :many
SELECT * FROM agent_messages WHERE chat_id = ? ORDER BY seq LIMIT 1000;

-- name: ListAgentMessagesFrom :many
SELECT * FROM agent_messages WHERE chat_id = ? AND seq >= ? ORDER BY seq LIMIT ?;

-- name: LastAgentMessage :one
SELECT CAST(COALESCE(MAX(seq), 0) AS INTEGER) FROM agent_messages WHERE chat_id = ?;

-- name: CountAgentMessages :one
SELECT COUNT(*) FROM agent_messages WHERE chat_id = ?;

-- name: SetAgentChatPick :exec
UPDATE agent_chats SET device = ?, connection = ?, model = '', updated_at = ? WHERE id = ?;

-- name: SetAgentChatModel :exec
UPDATE agent_chats SET connection = ?, model = ? WHERE id = ?;

-- name: SetAgentChatObserve :exec
UPDATE agent_chats SET observe = ?, updated_at = ? WHERE id = ?;

-- name: RenameAgentChat :execrows
UPDATE agent_chats SET title = ?, title_by = 'owner' WHERE id = ?;

-- name: NameAgentChat :execrows
UPDATE agent_chats SET title = ?, title_by = 'model' WHERE id = ? AND title_by = 'first';

-- name: SetFirstAgentChatTitle :execrows
UPDATE agent_chats SET title = ? WHERE id = ? AND title_by = 'first';

-- name: AddAgentChatTitleTry :exec
UPDATE agent_chats SET title_tries = title_tries + 1 WHERE id = ?;

-- name: SetAgentChatReplies :execrows
-- Replies belong to the last message there is; a message that came meanwhile leaves them out.
UPDATE agent_chats SET replies = sqlc.arg(replies), replies_seq = sqlc.arg(seq)
WHERE agent_chats.id = sqlc.arg(id)
  AND (SELECT CAST(COALESCE(MAX(m.seq), 0) AS INTEGER) FROM agent_messages AS m WHERE m.chat_id = sqlc.arg(id)) = CAST(sqlc.arg(seq) AS INTEGER);

-- name: DropAgentChatReplies :exec
UPDATE agent_chats SET replies = '[]', replies_seq = 0 WHERE id = ?;

-- name: PutAgentChatNext :execrows
UPDATE agent_chats SET next_message = ? WHERE id = ? AND next_message = '';

-- name: TakeAgentChatNext :execrows
UPDATE agent_chats SET next_message = '' WHERE id = sqlc.arg(id) AND next_message = sqlc.arg(message) AND next_message != '';

-- name: ListAgentChatsWithNext :many
SELECT id FROM agent_chats WHERE next_message != '' ORDER BY updated_at, id LIMIT ?;

-- name: ListAgentConnections :many
SELECT * FROM agent_connections ORDER BY created_at, rowid LIMIT 100;

-- name: GetAgentConnection :one
SELECT * FROM agent_connections WHERE id = ?;

-- name: CountAgentConnections :one
SELECT COUNT(*) FROM agent_connections;

-- name: InsertAgentConnection :exec
INSERT INTO agent_connections (id, name, kind, provider, model, base_url, secret_id, is_default, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DeleteAgentConnection :execrows
DELETE FROM agent_connections WHERE id = ?;

-- name: SetAgentConnectionDefault :execrows
UPDATE agent_connections SET is_default = CASE WHEN agent_connections.id = sqlc.arg(pick) THEN 1 ELSE 0 END, updated_at = sqlc.arg(updated_at) WHERE EXISTS (SELECT 1 FROM agent_connections AS c WHERE c.id = sqlc.arg(pick));

-- name: PromoteOldestAgentConnection :exec
UPDATE agent_connections SET is_default = 1 WHERE id = (SELECT c.id FROM agent_connections AS c WHERE c.kind = 'model' ORDER BY c.created_at, c.rowid LIMIT 1) AND NOT EXISTS (SELECT 1 FROM agent_connections AS c WHERE c.is_default = 1);

-- name: SetAgentConnectionTest :exec
UPDATE agent_connections SET tested_at = ?, test_ok = ?, test_error = ? WHERE id = ?;

-- name: CountDefaultAgentConnections :one
SELECT COUNT(*) FROM agent_connections WHERE is_default = 1;

-- name: SetAgentConnectionModel :execrows
UPDATE agent_connections SET model = ?, updated_at = ? WHERE id = ?;

-- name: SetAgentConnectionBaseURL :execrows
UPDATE agent_connections SET base_url = ?, updated_at = ? WHERE id = ? AND kind = 'model' AND provider = 'compatible' AND secret_id = '';

-- name: SetAgentChatSession :exec
UPDATE agent_chats SET session = sqlc.arg(session), session_connection = sqlc.arg(connection),
  session_seq = (SELECT CAST(COALESCE(MAX(m.seq), 0) AS INTEGER) FROM agent_messages AS m WHERE m.chat_id = sqlc.arg(id))
WHERE agent_chats.id = sqlc.arg(id);
