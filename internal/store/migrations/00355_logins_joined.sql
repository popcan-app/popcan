-- +goose Up
ALTER TABLE stash_entries ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE stash_entries ADD COLUMN joined_into TEXT NOT NULL DEFAULT '';
ALTER TABLE stash_entries ADD COLUMN gave TEXT NOT NULL DEFAULT '';
CREATE INDEX stash_entries_joined ON stash_entries (joined_into) WHERE joined_into != '';

CREATE TABLE stash_apart (
  a TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  b TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  PRIMARY KEY (a, b)
) WITHOUT ROWID;

CREATE TABLE stash_tidied (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  at INTEGER NOT NULL,
  joined INTEGER NOT NULL
);

-- +goose Down
UPDATE stash_entries SET own = 1, access = 'me' WHERE deleted_at > 0 OR joined_into != '';
DROP TABLE stash_tidied;
DROP TABLE stash_apart;
DROP INDEX stash_entries_joined;
ALTER TABLE stash_entries DROP COLUMN gave;
ALTER TABLE stash_entries DROP COLUMN joined_into;
ALTER TABLE stash_entries DROP COLUMN deleted_at;
