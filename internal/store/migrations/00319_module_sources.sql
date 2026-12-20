-- +goose Up
CREATE TABLE module_sources (
  skill TEXT NOT NULL,
  source TEXT NOT NULL,
  data TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL DEFAULT 0,
  tree TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  class TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0,
  tried_at INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (skill, source)
);

-- +goose Down
DROP TABLE module_sources;
