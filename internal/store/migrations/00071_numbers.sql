-- +goose Up
CREATE TABLE tel_accounts (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  name TEXT NOT NULL,
  account TEXT NOT NULL DEFAULT '',
  secret_id TEXT NOT NULL DEFAULT '',
  public_key TEXT NOT NULL DEFAULT '',
  hook_id TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX tel_accounts_hook ON tel_accounts (hook_id);

CREATE TABLE tel_lines (
  id TEXT PRIMARY KEY,
  account_id TEXT NOT NULL REFERENCES tel_accounts (id) ON DELETE CASCADE,
  number TEXT NOT NULL,
  remote_id TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL,
  accent TEXT NOT NULL DEFAULT 'primary',
  caps TEXT NOT NULL DEFAULT '[]',
  enabled INTEGER NOT NULL DEFAULT 1,
  polled_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX tel_lines_number ON tel_lines (account_id, number);
CREATE INDEX tel_lines_lookup ON tel_lines (number);

CREATE TABLE tel_threads (
  id TEXT PRIMARY KEY,
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  peer TEXT NOT NULL,
  last_text TEXT NOT NULL DEFAULT '',
  last_dir TEXT NOT NULL DEFAULT 'in',
  last_at INTEGER NOT NULL,
  unread INTEGER NOT NULL DEFAULT 0,
  has_code INTEGER NOT NULL DEFAULT 0,
  lure INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX tel_threads_peer ON tel_threads (line_id, peer);
CREATE INDEX tel_threads_recent ON tel_threads (last_at DESC, id DESC);

CREATE TABLE tel_messages (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  thread_id TEXT NOT NULL REFERENCES tel_threads (id) ON DELETE CASCADE,
  direction TEXT NOT NULL,
  text TEXT NOT NULL,
  code TEXT NOT NULL DEFAULT '',
  lure INTEGER NOT NULL DEFAULT 0,
  remote_id TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL,
  at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX tel_messages_thread ON tel_messages (thread_id, at, seq);
CREATE UNIQUE INDEX tel_messages_remote ON tel_messages (thread_id, remote_id) WHERE remote_id != '';

CREATE TABLE tel_calls (
  id TEXT PRIMARY KEY,
  line_id TEXT NOT NULL REFERENCES tel_lines (id) ON DELETE CASCADE,
  peer TEXT NOT NULL,
  direction TEXT NOT NULL,
  status TEXT NOT NULL,
  duration INTEGER NOT NULL DEFAULT 0,
  remote_id TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL
);
CREATE INDEX tel_calls_recent ON tel_calls (at DESC, id DESC);
CREATE UNIQUE INDEX tel_calls_remote ON tel_calls (line_id, remote_id) WHERE remote_id != '';

CREATE TABLE tel_blocked (
  number TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE tel_blocked;
DROP TABLE tel_calls;
DROP TABLE tel_messages;
DROP TABLE tel_threads;
DROP TABLE tel_lines;
DROP TABLE tel_accounts;
