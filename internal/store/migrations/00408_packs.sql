-- +goose Up
CREATE TABLE pack_sources (
  id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, address TEXT NOT NULL UNIQUE,
  access TEXT NOT NULL, secret TEXT NOT NULL DEFAULT '', public_key TEXT NOT NULL DEFAULT '',
  host_key TEXT NOT NULL DEFAULT '', is_off INTEGER NOT NULL DEFAULT 0, commit_hash TEXT NOT NULL DEFAULT '',
  read_at INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE packs (
  id TEXT PRIMARY KEY, source TEXT NOT NULL, source_name TEXT NOT NULL, version INTEGER NOT NULL,
  digest TEXT NOT NULL, commit_hash TEXT NOT NULL, header TEXT NOT NULL, base_ref TEXT NOT NULL,
  state TEXT NOT NULL, step TEXT NOT NULL DEFAULT '', code TEXT NOT NULL DEFAULT '',
  stopped TEXT NOT NULL DEFAULT '', run_anyway INTEGER NOT NULL DEFAULT 0,
  next TEXT NOT NULL DEFAULT '', added_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE pack_seen (
  source TEXT NOT NULL, pack TEXT NOT NULL, version INTEGER NOT NULL, digest TEXT NOT NULL,
  seen_at INTEGER NOT NULL, PRIMARY KEY (source, pack, version)
) STRICT;
CREATE TABLE pack_withdrawn (
  source TEXT NOT NULL, pack TEXT NOT NULL, version INTEGER NOT NULL, why TEXT NOT NULL, on_day TEXT NOT NULL,
  PRIMARY KEY (source, pack, version)
) STRICT;
CREATE TABLE pack_shares (
  id TEXT PRIMARY KEY, pack TEXT NOT NULL, state TEXT NOT NULL, created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE skill_settings (
  slug TEXT NOT NULL, name TEXT NOT NULL, value TEXT NOT NULL, gone_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (slug, name)
) STRICT;
CREATE TABLE pack_forks (
  source TEXT PRIMARY KEY, address TEXT NOT NULL, login TEXT NOT NULL, secret TEXT NOT NULL,
  public_key TEXT NOT NULL, host_key TEXT NOT NULL DEFAULT '', refused_key TEXT NOT NULL DEFAULT ''
) STRICT;
