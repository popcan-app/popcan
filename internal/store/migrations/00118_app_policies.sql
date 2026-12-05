-- +goose Up
CREATE TABLE app_policies (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  agents_blocked INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);

-- +goose Down
DROP TABLE app_policies;
