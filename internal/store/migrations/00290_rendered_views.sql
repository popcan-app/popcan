-- +goose Up
ALTER TABLE skills ADD COLUMN databases TEXT NOT NULL DEFAULT '[]';
CREATE TABLE rendered_views (
  skill TEXT NOT NULL,
  name TEXT NOT NULL,
  size TEXT NOT NULL DEFAULT '' CHECK (size IN ('', 's', 'm', 'l', 'w')),
  kind TEXT NOT NULL CHECK (kind IN ('widget', 'wallet')),
  item TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  tables TEXT NOT NULL DEFAULT '',
  data_version TEXT NOT NULL DEFAULT '',
  code_version TEXT NOT NULL DEFAULT '',
  rendered_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  error_at INTEGER NOT NULL DEFAULT 0,
  tried TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill, name, size)
);
CREATE INDEX rendered_views_item ON rendered_views (item) WHERE item != '';

-- +goose Down
DROP TABLE rendered_views;
ALTER TABLE skills DROP COLUMN databases;
