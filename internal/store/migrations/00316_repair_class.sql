-- +goose Up
ALTER TABLE repairs ADD COLUMN verdict TEXT NOT NULL DEFAULT '';
ALTER TABLE repairs ADD COLUMN watch INTEGER NOT NULL DEFAULT 0;
ALTER TABLE repairs ADD COLUMN regressed_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX repairs_ref ON repairs (ref, created_at);
CREATE TABLE repair_retries (
  task_id TEXT PRIMARY KEY,
  skill TEXT NOT NULL,
  ref TEXT NOT NULL,
  run TEXT NOT NULL,
  host TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL,
  first_at INTEGER NOT NULL,
  next_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE repair_retries;
DROP INDEX repairs_ref;
ALTER TABLE repairs DROP COLUMN regressed_at;
ALTER TABLE repairs DROP COLUMN watch;
ALTER TABLE repairs DROP COLUMN verdict;
