-- +goose Up
CREATE TABLE skill_artifacts (
  slug TEXT NOT NULL REFERENCES skills (slug) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  content BLOB NOT NULL,
  size_bytes INTEGER NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  saved_at INTEGER NOT NULL,
  seq INTEGER NOT NULL,
  PRIMARY KEY (slug, name)
);

-- +goose Down
DROP TABLE skill_artifacts;
