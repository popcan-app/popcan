-- +goose Up
CREATE TABLE tunnel (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  account TEXT NOT NULL,
  zone TEXT NOT NULL,
  zone_name TEXT NOT NULL,
  name TEXT NOT NULL,
  tunnel TEXT NOT NULL DEFAULT '',
  panel TEXT NOT NULL,
  pages TEXT NOT NULL DEFAULT '',
  panel_record TEXT NOT NULL DEFAULT '',
  pages_record TEXT NOT NULL DEFAULT '',
  token_secret TEXT NOT NULL,
  key_secret TEXT NOT NULL DEFAULT '',
  old_origin TEXT NOT NULL DEFAULT '',
  old_pages_origin TEXT NOT NULL DEFAULT '',
  ready INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE tunnel;
