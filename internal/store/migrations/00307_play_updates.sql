-- +goose Up
CREATE TABLE play_updates (
  package TEXT PRIMARY KEY,
  installed_code INTEGER NOT NULL,
  version_code INTEGER NOT NULL,
  version_name TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  signers TEXT NOT NULL DEFAULT '[]',
  whats_new TEXT NOT NULL DEFAULT '',
  told INTEGER NOT NULL DEFAULT 0,
  found_at INTEGER NOT NULL
);
CREATE TABLE play_checks (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  checked_at INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  fails INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  apps INTEGER NOT NULL DEFAULT 0
);
INSERT INTO play_checks (id) VALUES (1);

-- +goose Down
DROP TABLE play_checks;
DROP TABLE play_updates;
