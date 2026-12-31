-- +goose Up
ALTER TABLE people ADD COLUMN login TEXT NOT NULL DEFAULT '';

-- All that were ever given out.
CREATE TABLE people_names (name TEXT PRIMARY KEY) STRICT;

-- When it was joined or made. 0 is a login the owner typed that is not joined, -1 one of Popcan's that is still to be made.
ALTER TABLE people_logins ADD COLUMN good_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE oidc_keys (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  key BLOB NOT NULL,
  salt BLOB NOT NULL,
  owner TEXT NOT NULL,
  made_at INTEGER NOT NULL
) STRICT;

CREATE TABLE server_app_sign_ins (
  app TEXT PRIMARY KEY REFERENCES server_apps (id) ON DELETE CASCADE,
  -- Empty before the first arrangement.
  state TEXT NOT NULL DEFAULT '' CHECK (state IN ('', 'waits', 'on', 'own', 'elsewhere', 'fails')),
  code TEXT NOT NULL DEFAULT '',
  step TEXT NOT NULL DEFAULT '',
  open INTEGER NOT NULL DEFAULT 0 CHECK (open IN (0, 1)),
  -- -1 is that the owner wants it set up again, whatever is filled in there.
  begun_at INTEGER NOT NULL DEFAULT 0,
  -- The first success. 0 makes the next time the first.
  on_at INTEGER NOT NULL DEFAULT 0,
  done TEXT NOT NULL DEFAULT '',
  -- That of the last arrangement, and the one the owner opened the app at.
  address TEXT NOT NULL DEFAULT '',
  seen TEXT NOT NULL DEFAULT '',
  form TEXT NOT NULL DEFAULT '',
  tries INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL
) STRICT;

CREATE TABLE server_app_settings (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('wanted', 'begun', 'done', 'yours', 'failed')),
  at INTEGER NOT NULL,
  PRIMARY KEY (app, name)
) STRICT;
