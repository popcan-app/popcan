-- +goose Up
CREATE TABLE mcp_server_oauth (
  server_id TEXT PRIMARY KEY REFERENCES mcp_servers (id) ON DELETE CASCADE,
  state TEXT NOT NULL,
  client_kind TEXT NOT NULL DEFAULT '',
  client_id TEXT NOT NULL DEFAULT '',
  client_method TEXT NOT NULL DEFAULT '',
  client_issuer TEXT NOT NULL DEFAULT '',
  client_redirect TEXT NOT NULL DEFAULT '',
  client_expires INTEGER NOT NULL DEFAULT 0,
  issuer TEXT NOT NULL DEFAULT '',
  token_url TEXT NOT NULL DEFAULT '',
  revoke_url TEXT NOT NULL DEFAULT '',
  resource TEXT NOT NULL DEFAULT '',
  scope TEXT NOT NULL DEFAULT '',
  wanted TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE mcp_server_oauth;
