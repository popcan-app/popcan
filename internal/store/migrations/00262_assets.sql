-- +goose Up
CREATE TABLE assets (
  id TEXT PRIMARY KEY,
  mime TEXT NOT NULL,
  size INTEGER NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  owner TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  last_used INTEGER NOT NULL
);
CREATE INDEX assets_owner ON assets (owner);
CREATE INDEX assets_last_used ON assets (last_used);

-- +goose Down
DROP TABLE assets;
