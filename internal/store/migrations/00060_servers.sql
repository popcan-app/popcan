-- +goose Up
CREATE TABLE endpoint (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  seed BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE servers (
  public_key BLOB PRIMARY KEY,
  name TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('main', 'member')),
  epoch INTEGER NOT NULL,
  address TEXT NOT NULL DEFAULT '',
  added_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE servers;
DROP TABLE endpoint;
