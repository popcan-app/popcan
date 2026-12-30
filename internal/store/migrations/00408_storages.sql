-- +goose Up
CREATE TABLE storage_places (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('own', 'outside')),
  state TEXT NOT NULL CHECK (state IN ('making', 'ready')),
  usual INTEGER NOT NULL DEFAULT 0 CHECK (usual IN (0, 1)),
  machine TEXT NOT NULL DEFAULT '',
  disk TEXT NOT NULL DEFAULT '',
  image TEXT NOT NULL DEFAULT '',
  placement INTEGER NOT NULL DEFAULT 1,
  provider TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  region TEXT NOT NULL DEFAULT '',
  access_key TEXT NOT NULL DEFAULT '',
  secret TEXT NOT NULL DEFAULT '',
  only_bucket TEXT NOT NULL DEFAULT '',
  can TEXT NOT NULL DEFAULT '{}',
  created_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX storage_places_usual ON storage_places (usual) WHERE usual = 1;

CREATE TABLE storage_buckets (
  name TEXT PRIMARY KEY,
  app TEXT NOT NULL DEFAULT '',
  app_title TEXT NOT NULL DEFAULT '',
  app_gone_at INTEGER NOT NULL DEFAULT 0,
  slot TEXT NOT NULL DEFAULT '',
  ask TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK (state IN ('making', 'ready')),
  closed TEXT NOT NULL DEFAULT '' CHECK (closed IN ('', 'unseen', 'moved', 'gone')),
  storage TEXT NOT NULL REFERENCES storage_places (id),
  bucket TEXT NOT NULL,
  gen INTEGER NOT NULL DEFAULT 1,
  most INTEGER NOT NULL DEFAULT 0,
  public TEXT NOT NULL DEFAULT '[]',
  origins TEXT NOT NULL DEFAULT '[]',
  asked INTEGER NOT NULL DEFAULT 0 CHECK (asked IN (0, 1)),
  asked_open INTEGER NOT NULL DEFAULT 0 CHECK (asked_open IN (0, 1)),
  backup INTEGER NOT NULL DEFAULT 1 CHECK (backup IN (0, 1)),
  bytes INTEGER NOT NULL DEFAULT 0,
  files INTEGER NOT NULL DEFAULT 0,
  measured_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX storage_buckets_side ON storage_buckets (storage, bucket);
CREATE UNIQUE INDEX storage_buckets_slot ON storage_buckets (app, slot) WHERE app != '' AND app_gone_at = 0;

CREATE TABLE storage_keys (
  id TEXT PRIMARY KEY,
  secret TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('app', 'program', 'person', 'link')),
  name TEXT NOT NULL DEFAULT '',
  app TEXT NOT NULL DEFAULT '',
  rights TEXT NOT NULL,
  ends_at INTEGER NOT NULL DEFAULT 0,
  used_at INTEGER NOT NULL DEFAULT 0,
  used_from TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX storage_keys_app ON storage_keys (app) WHERE kind = 'app';

CREATE TABLE storage_moves (
  id TEXT PRIMARY KEY,
  bucket TEXT NOT NULL,
  from_storage TEXT NOT NULL,
  from_bucket TEXT NOT NULL,
  to_storage TEXT NOT NULL,
  to_bucket TEXT NOT NULL,
  back INTEGER NOT NULL DEFAULT 0 CHECK (back IN (0, 1)),
  step TEXT NOT NULL CHECK (step IN ('look', 'planned', 'copy', 'compare', 'wait', 'switch', 'open', 'over', 'ended')),
  paused INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
  code TEXT NOT NULL DEFAULT '',
  old TEXT NOT NULL DEFAULT '' CHECK (old IN ('', 'there', 'kept', 'removing')),
  data TEXT NOT NULL DEFAULT '{}',
  began_at INTEGER NOT NULL,
  step_at INTEGER NOT NULL,
  switched_at INTEGER NOT NULL DEFAULT 0,
  until_at INTEGER NOT NULL DEFAULT 0,
  ended_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE UNIQUE INDEX storage_moves_running ON storage_moves (bucket) WHERE step NOT IN ('over', 'ended');
