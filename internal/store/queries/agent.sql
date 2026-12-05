-- name: InsertAgentChat :exec
INSERT INTO agent_chats (id, title, source, task_id, device, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'idle', ?, ?);

-- name: GetAgentChat :one
SELECT * FROM agent_chats WHERE id = ?;

-- name: ListAgentChats :many
SELECT * FROM agent_chats ORDER BY updated_at DESC, id DESC LIMIT ?;

-- name: CountAgentChats :one
SELECT COUNT(*) FROM agent_chats;

-- name: OldestAgentChat :one
SELECT id FROM agent_chats WHERE status != 'running' ORDER BY updated_at, id LIMIT 1;

-- name: DeleteAgentChat :execrows
DELETE FROM agent_chats WHERE id = ?;

-- name: SetAgentChatStatus :exec
UPDATE agent_chats SET status = ?, error = ?, updated_at = ? WHERE id = ?;

-- name: AddAgentChatUsage :exec
UPDATE agent_chats SET input_tokens = input_tokens + ?, output_tokens = output_tokens + ?, updated_at = ? WHERE id = ?;

-- name: FailRunningAgentChats :exec
UPDATE agent_chats SET status = 'failed', error = 'interrupted by a restart' WHERE status = 'running';

-- name: InsertAgentMessage :exec
INSERT INTO agent_messages (chat_id, role, content, created_at) VALUES (?, ?, ?, ?);

-- name: AddAgentChatBytes :exec
UPDATE agent_chats SET bytes = bytes + ? WHERE id = ?;

-- name: ListAgentMessages :many
SELECT * FROM agent_messages WHERE chat_id = ? ORDER BY seq LIMIT 1000;

-- name: CountAgentMessages :one
SELECT COUNT(*) FROM agent_messages WHERE chat_id = ?;
