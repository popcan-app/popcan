-- +goose Up
CREATE TABLE device_net (
  device TEXT PRIMARY KEY,
  token TEXT NOT NULL,
  generation INTEGER NOT NULL DEFAULT 0,
  applied INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  warnings TEXT NOT NULL DEFAULT '[]',
  applied_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE app_exits (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  exit TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

-- +goose Down
DROP TABLE app_exits;
DROP TABLE device_net;
