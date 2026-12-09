-- +goose Up
CREATE TABLE skill_remote (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  url TEXT NOT NULL,
  branch TEXT NOT NULL,
  secret_id TEXT NOT NULL,
  public_key TEXT NOT NULL,
  host_key TEXT NOT NULL DEFAULT '',
  last_pushed TEXT NOT NULL DEFAULT '',
  last_pushed_at INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE skill_remote;
