-- +goose Up
ALTER TABLE owner ADD COLUMN password_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE api_tokens ADD COLUMN idle_seconds INTEGER NOT NULL DEFAULT 0;
CREATE TABLE address_checks (
  kind TEXT PRIMARY KEY CHECK (kind IN ('panel', 'pages')),
  address TEXT NOT NULL,
  at INTEGER NOT NULL,
  problems TEXT NOT NULL DEFAULT '[]',
  host TEXT NOT NULL DEFAULT '',
  proxy TEXT NOT NULL DEFAULT ''
);
CREATE TABLE address_before (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  origin TEXT NOT NULL
);
CREATE TABLE tunnel_try (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  doing TEXT NOT NULL CHECK (doing IN ('connect', 'disconnect')),
  code TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE TABLE versions (
  part TEXT PRIMARY KEY,
  version TEXT NOT NULL,
  since INTEGER NOT NULL
);

-- +goose Down
DROP TABLE versions;
DROP TABLE tunnel_try;
DROP TABLE address_before;
DROP TABLE address_checks;
ALTER TABLE api_tokens DROP COLUMN idle_seconds;
ALTER TABLE owner DROP COLUMN password_at;
