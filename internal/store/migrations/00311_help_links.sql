-- +goose Up
CREATE TABLE help_links (
  id TEXT PRIMARY KEY,
  mode TEXT NOT NULL,
  display INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  opened_at INTEGER NOT NULL DEFAULT 0,
  token_hash BLOB NOT NULL,
  helper_hash BLOB NOT NULL,
  state TEXT NOT NULL,
  ended TEXT NOT NULL DEFAULT '',
  inputs INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX help_links_created ON help_links (created_at);

-- +goose Down
DROP TABLE help_links;
