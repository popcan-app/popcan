-- +goose Up
CREATE TABLE device_keys (
  id TEXT PRIMARY KEY,
  purpose TEXT NOT NULL,
  app TEXT REFERENCES server_apps (id) ON DELETE CASCADE,
  -- Nobody is the owner.
  person TEXT REFERENCES people (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL DEFAULT 0,
  CHECK (purpose != 'app' OR app IS NOT NULL)
) STRICT;
CREATE INDEX device_keys_app ON device_keys (app);
CREATE INDEX device_keys_person ON device_keys (person);
