-- +goose Up
CREATE TABLE home_layout (
  widget_id TEXT PRIMARY KEY,
  position INTEGER NOT NULL,
  size TEXT NOT NULL DEFAULT '',
  tone TEXT NOT NULL DEFAULT '',
  hidden INTEGER NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE home_layout;
