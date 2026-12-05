-- +goose Up
CREATE TABLE widgets (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  title TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT '',
  accent TEXT NOT NULL DEFAULT 'primary',
  blocks TEXT NOT NULL DEFAULT '[]',
  size TEXT NOT NULL DEFAULT 's',
  tone TEXT NOT NULL DEFAULT 'plain',
  position INTEGER NOT NULL DEFAULT 0,
  hidden INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX widgets_owner ON widgets (owner);

-- +goose Down
DROP TABLE widgets;
