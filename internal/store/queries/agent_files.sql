-- name: InsertAgentFile :exec
INSERT INTO agent_files (id, uploader, name, mime, kind, size, picture_mime, created_at, picture, data) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UnsentAgentFile :one
SELECT id, name, mime, kind, size FROM agent_files WHERE id = ? AND uploader = ? AND chat_id IS NULL;

-- name: ClaimAgentFile :execrows
UPDATE agent_files SET chat_id = CAST(sqlc.arg(chat) AS TEXT) WHERE id = sqlc.arg(id) AND uploader = sqlc.arg(uploader) AND chat_id IS NULL;

-- name: ReleaseAgentFile :exec
UPDATE agent_files SET chat_id = NULL, created_at = sqlc.arg(at) WHERE id = sqlc.arg(id) AND chat_id = CAST(sqlc.arg(chat) AS TEXT);

-- name: DeleteUnsentAgentFile :execrows
DELETE FROM agent_files WHERE id = ? AND uploader = ? AND chat_id IS NULL;

-- name: DropOldUnsentAgentFiles :exec
DELETE FROM agent_files WHERE chat_id IS NULL AND created_at < ?;

-- name: KeepNewestUnsentAgentFiles :exec
DELETE FROM agent_files WHERE id IN (SELECT f.id FROM agent_files AS f WHERE f.uploader = sqlc.arg(uploader) AND f.chat_id IS NULL ORDER BY f.created_at DESC, f.rowid DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: AgentFilesSize :one
SELECT CAST(COALESCE(SUM(size), 0) AS INTEGER) FROM agent_files;

-- name: AgentFilesOfChat :one
SELECT COUNT(*) AS files, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes FROM agent_files WHERE chat_id = CAST(sqlc.arg(chat) AS TEXT);

-- name: ChatAgentFile :one
SELECT id, name, mime, kind, size, picture_mime FROM agent_files WHERE id = ? AND chat_id = CAST(sqlc.arg(chat) AS TEXT);

-- name: ChatAgentFileData :one
SELECT data FROM agent_files WHERE id = ? AND chat_id = CAST(sqlc.arg(chat) AS TEXT);

-- name: ChatAgentFilePart :one
SELECT CAST(substr(data, sqlc.arg(start), sqlc.arg(length)) AS BLOB) FROM agent_files WHERE id = sqlc.arg(id) AND chat_id = CAST(sqlc.arg(chat) AS TEXT);

-- name: ChatAgentFilePicture :one
SELECT picture FROM agent_files WHERE id = ? AND chat_id = CAST(sqlc.arg(chat) AS TEXT);
