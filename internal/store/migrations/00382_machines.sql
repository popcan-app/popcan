-- +goose Up
CREATE TABLE machines (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  public_key TEXT NOT NULL UNIQUE,
  address TEXT NOT NULL,
  state TEXT NOT NULL DEFAULT 'joined' CHECK (state IN ('joined', 'leaving', 'removed')),
  exit_on INTEGER NOT NULL DEFAULT 0,
  facts TEXT NOT NULL DEFAULT '',
  networks TEXT NOT NULL DEFAULT '',
  joined_from TEXT NOT NULL DEFAULT '',
  joined_at INTEGER NOT NULL,
  seen_at INTEGER NOT NULL DEFAULT 0,
  told_at INTEGER NOT NULL DEFAULT 0,
  removed_at INTEGER NOT NULL DEFAULT 0,
  fills_from INTEGER NOT NULL DEFAULT 0,
  fills_stopped_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX machines_address ON machines (address) WHERE state != 'removed';

CREATE TABLE machine_codes (
  id TEXT PRIMARY KEY,
  public_key TEXT NOT NULL UNIQUE,
  address TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  machine TEXT NOT NULL DEFAULT '',
  used_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE machine_self (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  machine TEXT NOT NULL REFERENCES machines (id),
  key_secret TEXT NOT NULL
);

ALTER TABLE devices ADD COLUMN machine TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN placement INTEGER NOT NULL DEFAULT 1;

CREATE TABLE phone_fills (
  machine TEXT NOT NULL REFERENCES machines (id) ON DELETE CASCADE,
  entry TEXT NOT NULL,
  target TEXT NOT NULL,
  allowed_at INTEGER NOT NULL DEFAULT 0,
  asked_at INTEGER NOT NULL,
  filled_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (machine, entry, target)
);
