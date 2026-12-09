-- +goose Up
ALTER TABLE runs ADD COLUMN failure TEXT NOT NULL DEFAULT '';
ALTER TABLE runs ADD COLUMN resume_of TEXT NOT NULL DEFAULT '';
CREATE INDEX runs_ref ON runs (ref, finished_at);
CREATE TABLE repairs (
  id TEXT PRIMARY KEY,
  skill TEXT NOT NULL,
  ref TEXT NOT NULL,
  signature TEXT NOT NULL,
  tree TEXT NOT NULL,
  run TEXT NOT NULL,
  status TEXT NOT NULL,
  chat TEXT NOT NULL DEFAULT '',
  fixed_tree TEXT NOT NULL DEFAULT '',
  resumed TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX repairs_skill ON repairs (skill, created_at);

-- +goose Down
DROP TABLE repairs;
DROP INDEX runs_ref;
ALTER TABLE runs DROP COLUMN resume_of;
ALTER TABLE runs DROP COLUMN failure;
