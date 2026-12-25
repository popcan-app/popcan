-- +goose Up
CREATE TABLE server_apps (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  machine TEXT NOT NULL DEFAULT '',
  placement INTEGER NOT NULL DEFAULT 1,
  plan TEXT NOT NULL DEFAULT '',
  wanted INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL,
  code TEXT NOT NULL DEFAULT '',
  since INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE server_app_names (
  app TEXT PRIMARY KEY,
  placement INTEGER NOT NULL
);

CREATE TABLE server_app_plans (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  hash TEXT NOT NULL,
  plan TEXT NOT NULL,
  tree TEXT NOT NULL,
  approved_at INTEGER NOT NULL DEFAULT 0,
  approved_by TEXT NOT NULL DEFAULT '',
  asked_at INTEGER NOT NULL DEFAULT 0,
  asked_by TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  PRIMARY KEY (app, hash)
);

CREATE TABLE server_app_files (
  id INTEGER PRIMARY KEY,
  app TEXT NOT NULL,
  tree TEXT NOT NULL,
  files TEXT NOT NULL,
  UNIQUE (app, tree)
);

CREATE TABLE server_app_secrets (
  app TEXT NOT NULL REFERENCES server_apps (id),
  name TEXT NOT NULL,
  secret TEXT NOT NULL,
  PRIMARY KEY (app, name)
);

CREATE TABLE server_jobs (
  id TEXT PRIMARY KEY,
  thing TEXT NOT NULL,
  kind TEXT NOT NULL,
  step TEXT NOT NULL,
  data TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('running', 'done', 'failed', 'back')),
  code TEXT NOT NULL DEFAULT '',
  stopping INTEGER NOT NULL DEFAULT 0,
  actor TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  ended_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX server_jobs_one ON server_jobs (thing) WHERE status = 'running';
CREATE INDEX server_jobs_thing ON server_jobs (thing, started_at DESC, id DESC);

CREATE TABLE people (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  webauthn_id BLOB NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  seen_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE people_passkeys (
  id TEXT PRIMARY KEY,
  person TEXT NOT NULL REFERENCES people (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  credential TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX people_passkeys_person ON people_passkeys (person);

CREATE TABLE people_invites (
  hash TEXT PRIMARY KEY,
  person TEXT NOT NULL UNIQUE REFERENCES people (id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE people_apps (
  person TEXT NOT NULL REFERENCES people (id) ON DELETE CASCADE,
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  role TEXT NOT NULL DEFAULT 'user',
  PRIMARY KEY (person, app)
);
CREATE INDEX people_apps_app ON people_apps (app);

CREATE TABLE people_logins (
  person TEXT NOT NULL REFERENCES people (id),
  app TEXT NOT NULL REFERENCES server_apps (id),
  login TEXT NOT NULL,
  secret TEXT NOT NULL,
  PRIMARY KEY (person, app)
);
CREATE INDEX people_logins_app ON people_logins (app);

CREATE TABLE people_sessions (
  token_hash TEXT PRIMARY KEY,
  person TEXT NOT NULL REFERENCES people (id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL,
  user_agent TEXT NOT NULL DEFAULT ''
);
CREATE INDEX people_sessions_person ON people_sessions (person);

CREATE TABLE door_sessions (
  hash TEXT PRIMARY KEY,
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  owner_session TEXT REFERENCES sessions (token_hash) ON DELETE CASCADE,
  member_session TEXT REFERENCES people_sessions (token_hash) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL,
  CHECK ((owner_session IS NULL) != (member_session IS NULL))
);
CREATE INDEX door_sessions_app ON door_sessions (app);
CREATE INDEX door_sessions_owner ON door_sessions (owner_session);
CREATE INDEX door_sessions_member ON door_sessions (member_session);
