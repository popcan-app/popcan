-- +goose Up
CREATE TABLE npm_locks (
  pins TEXT PRIMARY KEY,
  lock TEXT NOT NULL,
  bundle TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  used_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE npm_locks;
