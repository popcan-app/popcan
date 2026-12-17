-- +goose Up
CREATE TABLE app_jobs (
  id TEXT PRIMARY KEY,
  app TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('install', 'update', 'file')),
  source TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  upload TEXT NOT NULL DEFAULT '',
  version_code INTEGER NOT NULL DEFAULT 0,
  version_name TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  signers TEXT NOT NULL DEFAULT '[]',
  permissions TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('queued', 'waiting', 'downloading', 'installing', 'done', 'failed', 'cancelled')),
  reason TEXT NOT NULL DEFAULT '',
  begun TEXT NOT NULL DEFAULT '' CHECK (begun IN ('', 'new', 'over')),
  auto INTEGER NOT NULL DEFAULT 0,
  kind_by TEXT NOT NULL DEFAULT 'owner',
  actor TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX app_jobs_one ON app_jobs (app) WHERE finished_at = 0;
CREATE INDEX app_jobs_created ON app_jobs (created_at, id);

-- +goose Down
DROP TABLE app_jobs;
