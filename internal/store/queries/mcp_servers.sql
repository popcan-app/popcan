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
SELECT * FROM mcp_server_tools WHERE server_id = ? AND (missing_since = 0 OR missing_since >= (SELECT checked_at FROM mcp_servers WHERE id = server_id)) ORDER BY name;

-- name: ListKeptMCPServerTools :many
SELECT * FROM mcp_server_tools WHERE server_id = ? ORDER BY name;

-- name: ListAllMCPServerTools :many
SELECT * FROM mcp_server_tools WHERE (missing_since = 0 OR missing_since >= (SELECT checked_at FROM mcp_servers WHERE id = server_id)) ORDER BY server_id, name;

-- name: UpsertMCPServerTool :exec
INSERT INTO mcp_server_tools (server_id, name, title, description, schema, hash, approved_hash, enabled, mutates, ask)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 1)
ON CONFLICT (server_id, name) DO UPDATE SET
  title = excluded.title,
  description = excluded.description,
  schema = excluded.schema,
  hash = excluded.hash,
  missing_since = 0;

-- name: SetMCPServerToolMissing :exec
UPDATE mcp_server_tools SET missing_since = ? WHERE server_id = ? AND name = ?;

-- name: DeleteMCPServerTool :exec
DELETE FROM mcp_server_tools WHERE server_id = ? AND name = ?;

-- name: SetMCPServerTool :exec
UPDATE mcp_server_tools SET enabled = ?, mutates = ?, ask = ?, approved_hash = ? WHERE server_id = ? AND name = ?;

-- name: SetMCPServerSecret :execrows
UPDATE mcp_servers SET secret_id = ? WHERE id = ?;

-- name: GetMCPServerOAuth :one
SELECT * FROM mcp_server_oauth WHERE server_id = ?;

-- name: ListMCPServerOAuth :many
SELECT * FROM mcp_server_oauth;

-- name: PutMCPServerOAuth :exec
INSERT INTO mcp_server_oauth (server_id, state, client_kind, client_id, client_method, client_issuer, client_redirect, client_expires, issuer, token_url, revoke_url, resource, scope, wanted, expires_at, left_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (server_id) DO UPDATE SET
  state = excluded.state,
  client_kind = excluded.client_kind,
  client_id = excluded.client_id,
  client_method = excluded.client_method,
  client_issuer = excluded.client_issuer,
  client_redirect = excluded.client_redirect,
  client_expires = excluded.client_expires,
  issuer = excluded.issuer,
  token_url = excluded.token_url,
  revoke_url = excluded.revoke_url,
  resource = excluded.resource,
  scope = excluded.scope,
  wanted = excluded.wanted,
  expires_at = excluded.expires_at,
  left_at = excluded.left_at;
