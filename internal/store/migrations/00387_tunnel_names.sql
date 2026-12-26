-- +goose Up
ALTER TABLE tunnel ADD COLUMN apps INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tunnel ADD COLUMN old_apps_origin TEXT NOT NULL DEFAULT '';

CREATE TABLE tunnel_names (
  host TEXT PRIMARY KEY,
  tunnel INTEGER NOT NULL DEFAULT 1 REFERENCES tunnel (id) ON DELETE CASCADE,
  app TEXT NOT NULL,
  record TEXT NOT NULL DEFAULT '',
  taken INTEGER NOT NULL DEFAULT 0
);

DROP TABLE address_checks;
CREATE TABLE address_checks (
  kind TEXT PRIMARY KEY CHECK (kind IN ('panel', 'pages') OR kind LIKE 'app:%'),
  address TEXT NOT NULL,
  at INTEGER NOT NULL,
  problems TEXT NOT NULL DEFAULT '[]',
  host TEXT NOT NULL DEFAULT '',
  proxy TEXT NOT NULL DEFAULT ''
);
