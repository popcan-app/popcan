-- +goose Up
DELETE FROM stash_entries WHERE id IN (SELECT secret_id FROM call_users);
DROP TABLE call_users;
ALTER TABLE call_routes DROP COLUMN forwarding;
ALTER TABLE call_routes DROP COLUMN forward_to;
DELETE FROM settings WHERE key IN ('calls.sipListen', 'calls.ringSeconds');
ALTER TABLE tel_calls ADD COLUMN reason TEXT NOT NULL DEFAULT '';
CREATE TABLE call_dials (
  key TEXT PRIMARY KEY,
  at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE call_dials;
ALTER TABLE tel_calls DROP COLUMN reason;
ALTER TABLE call_routes ADD COLUMN forward_to TEXT NOT NULL DEFAULT '';
ALTER TABLE call_routes ADD COLUMN forwarding INTEGER NOT NULL DEFAULT 0;
CREATE TABLE call_users (
  name TEXT PRIMARY KEY,
  secret_id TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
