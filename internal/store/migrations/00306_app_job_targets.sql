-- +goose Up
ALTER TABLE app_jobs ADD COLUMN users TEXT NOT NULL DEFAULT '[]';
ALTER TABLE app_jobs ADD COLUMN held INTEGER NOT NULL DEFAULT 0;
CREATE TABLE app_held (
  app TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE app_held;
ALTER TABLE app_jobs DROP COLUMN held;
ALTER TABLE app_jobs DROP COLUMN users;
