-- name: ListMCPServers :many
SELECT * FROM mcp_servers ORDER BY name;

-- name: GetMCPServer :one
SELECT * FROM mcp_servers WHERE id = ?;

-- name: CountMCPServers :one
SELECT COUNT(*) FROM mcp_servers;

-- name: InsertMCPServer :exec
INSERT INTO mcp_servers (id, name, url, auth, secret_id, private, reach, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateMCPServer :exec
UPDATE mcp_servers SET reach = ?, enabled = ?, private = ?, updated_at = ? WHERE id = ?;

-- name: SetMCPServerCheck :exec
UPDATE mcp_servers SET checked_at = ?, error = ? WHERE id = ?;

-- name: DeleteMCPServer :exec
DELETE FROM mcp_servers WHERE id = ?;

-- name: ListMCPServerTools :many
SELECT * FROM mcp_server_tools WHERE server_id = ? ORDER BY name;

-- name: ListAllMCPServerTools :many
SELECT * FROM mcp_server_tools ORDER BY server_id, name;

-- name: UpsertMCPServerTool :exec
INSERT INTO mcp_server_tools (server_id, name, title, description, schema, hash, approved_hash, enabled, mutates, ask)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 1)
ON CONFLICT (server_id, name) DO UPDATE SET
  title = excluded.title,
  description = excluded.description,
  schema = excluded.schema,
  hash = excluded.hash;

-- name: DeleteMCPServerTool :exec
DELETE FROM mcp_server_tools WHERE server_id = ? AND name = ?;

-- name: SetMCPServerTool :exec
UPDATE mcp_server_tools SET enabled = ?, mutates = ?, ask = ?, approved_hash = ? WHERE server_id = ? AND name = ?;
