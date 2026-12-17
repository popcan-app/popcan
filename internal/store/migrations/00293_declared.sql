-- +goose Up
ALTER TABLE skill_approvals ADD COLUMN declared TEXT NOT NULL DEFAULT '';

CREATE TABLE stash_slots (
  key TEXT NOT NULL,
  profile INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL CHECK (kind IN ('account', 'secret', 'card')),
  title TEXT NOT NULL,
  fields TEXT NOT NULL DEFAULT '[]',
  apps TEXT NOT NULL DEFAULT '[]',
  sites TEXT NOT NULL DEFAULT '[]',
  skills TEXT NOT NULL DEFAULT '[]',
  entry_id TEXT REFERENCES stash_entries (id) ON DELETE SET NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (key, profile)
);

ALTER TABLE signin_requests ADD COLUMN slot TEXT NOT NULL DEFAULT '';
ALTER TABLE vpn_exits ADD COLUMN country TEXT NOT NULL DEFAULT '';
ALTER TABLE vpn_exits ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE vpn_exits DROP COLUMN tags;
ALTER TABLE vpn_exits DROP COLUMN country;
ALTER TABLE signin_requests DROP COLUMN slot;
DROP TABLE stash_slots;
ALTER TABLE skill_approvals DROP COLUMN declared;
