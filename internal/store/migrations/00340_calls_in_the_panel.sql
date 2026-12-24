-- +goose Up
DELETE FROM stash_entries WHERE id IN (SELECT secret_id FROM call_users);
DROP TABLE call_users;
ALTER TABLE call_routes DROP COLUMN forwarding;
ALTER TABLE call_routes DROP COLUMN forward_to;
DELETE FROM settings WHERE key = 'calls.sipListen';

-- +goose Down
ALTER TABLE call_routes ADD COLUMN forward_to TEXT NOT NULL DEFAULT '';
ALTER TABLE call_routes ADD COLUMN forwarding INTEGER NOT NULL DEFAULT 0;
CREATE TABLE call_users (
  name TEXT PRIMARY KEY,
  secret_id TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
