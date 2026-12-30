-- +goose Up
CREATE TABLE ticket_threads (
  ticket TEXT PRIMARY KEY,
  ours INTEGER NOT NULL DEFAULT 0,
  topic TEXT NOT NULL,
  state TEXT NOT NULL,
  closed_by TEXT NOT NULL DEFAULT '',
  closed_at INTEGER NOT NULL DEFAULT 0,
  reopen_until INTEGER NOT NULL DEFAULT 0,
  said INTEGER NOT NULL DEFAULT 0,
  read_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE ticket_letters (
  id TEXT PRIMARY KEY,
  ticket TEXT NOT NULL,
  kind TEXT NOT NULL,
  topic TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL DEFAULT '',
  about TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL DEFAULT 0,
  tries INTEGER NOT NULL DEFAULT 0,
  listed INTEGER NOT NULL DEFAULT 0,
  why TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ticket_letters_ticket ON ticket_letters (ticket, at);
CREATE INDEX ticket_letters_at ON ticket_letters (at);

CREATE TABLE ticket_messages (
  id TEXT PRIMARY KEY,
  ticket TEXT NOT NULL,
  text TEXT NOT NULL,
  at INTEGER NOT NULL,
  new INTEGER NOT NULL DEFAULT 0,
  seen INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX ticket_messages_ticket ON ticket_messages (ticket, at);

CREATE TABLE ticket_box (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  pop_id TEXT NOT NULL DEFAULT '',
  revision INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  found TEXT NOT NULL DEFAULT '',
  read_at INTEGER NOT NULL DEFAULT 0,
  good_at INTEGER NOT NULL DEFAULT 0,
  wanted_at INTEGER NOT NULL DEFAULT 0,
  waited INTEGER NOT NULL DEFAULT 0,
  hello_at INTEGER NOT NULL DEFAULT 0,
  hello_tries INTEGER NOT NULL DEFAULT 0,
  receipt_at INTEGER NOT NULL DEFAULT 0,
  receipt_tries INTEGER NOT NULL DEFAULT 0,
  letters_hold INTEGER NOT NULL DEFAULT 0,
  box_hold INTEGER NOT NULL DEFAULT 0,
  clock_wrong INTEGER NOT NULL DEFAULT 0,
  stopped TEXT NOT NULL DEFAULT ''
);

CREATE TABLE ticket_draft (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  topic TEXT NOT NULL,
  text TEXT NOT NULL,
  about TEXT NOT NULL,
  articles TEXT NOT NULL
);

CREATE TABLE link_deletions (
  pop_id TEXT PRIMARY KEY,
  asked_at INTEGER NOT NULL,
  sent_at INTEGER NOT NULL,
  tries INTEGER NOT NULL DEFAULT 1,
  hold INTEGER NOT NULL DEFAULT 0
);
