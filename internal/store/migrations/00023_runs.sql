-- +goose Up
CREATE TABLE runs (
  id TEXT PRIMARY KEY,
  ref TEXT NOT NULL,
  skill TEXT NOT NULL,
  function TEXT NOT NULL,
  caller TEXT NOT NULL,
  caller_kind TEXT NOT NULL,
  task_id TEXT NOT NULL DEFAULT '',
  device TEXT NOT NULL DEFAULT '',
  display INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL,
  steps TEXT NOT NULL DEFAULT '[]',
  logs TEXT NOT NULL DEFAULT '[]',
  result TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  queued_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX runs_queued_at ON runs (queued_at);
CREATE INDEX runs_task ON runs (task_id, queued_at);
CREATE INDEX runs_skill ON runs (skill, queued_at);

-- +goose Down
DROP TABLE runs;
