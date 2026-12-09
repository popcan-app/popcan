-- +goose Up
CREATE TABLE call_trunks (
  account_id TEXT PRIMARY KEY REFERENCES tel_accounts (id) ON DELETE CASCADE,
  line_id TEXT REFERENCES tel_lines (id) ON DELETE SET NULL,
  host TEXT NOT NULL,
  port INTEGER NOT NULL DEFAULT 0,
  transport TEXT NOT NULL DEFAULT 'udp',
  domain TEXT NOT NULL DEFAULT '',
  username TEXT NOT NULL,
  auth_user TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX call_trunks_line ON call_trunks (line_id) WHERE line_id IS NOT NULL;

CREATE TABLE call_routes (
  line_id TEXT PRIMARY KEY REFERENCES tel_lines (id) ON DELETE CASCADE,
  forwarding INTEGER NOT NULL DEFAULT 0,
  forward_to TEXT NOT NULL DEFAULT '',
  voicemail INTEGER NOT NULL DEFAULT 1,
  updated_at INTEGER NOT NULL
);

CREATE TABLE call_users (
  name TEXT PRIMARY KEY,
  secret_id TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

ALTER TABLE tel_calls ADD COLUMN source TEXT NOT NULL DEFAULT 'provider';
ALTER TABLE tel_calls ADD COLUMN handled_by TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN blocked_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN media TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN media_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tel_calls ADD COLUMN media_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tel_calls ADD COLUMN peaks TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN heard INTEGER NOT NULL DEFAULT 0;
CREATE INDEX tel_calls_media ON tel_calls (at) WHERE media != '';
CREATE INDEX tel_calls_peer ON tel_calls (peer, at DESC);

-- +goose Down
DROP INDEX tel_calls_peer;
DROP INDEX tel_calls_media;
ALTER TABLE tel_calls DROP COLUMN heard;
ALTER TABLE tel_calls DROP COLUMN peaks;
ALTER TABLE tel_calls DROP COLUMN media_bytes;
ALTER TABLE tel_calls DROP COLUMN media_seconds;
ALTER TABLE tel_calls DROP COLUMN media;
ALTER TABLE tel_calls DROP COLUMN blocked_reason;
ALTER TABLE tel_calls DROP COLUMN handled_by;
ALTER TABLE tel_calls DROP COLUMN source;
DROP TABLE call_users;
DROP TABLE call_routes;
DROP TABLE call_trunks;
