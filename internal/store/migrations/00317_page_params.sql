-- +goose Up
CREATE TABLE rendered_views_new (
  skill TEXT NOT NULL,
  name TEXT NOT NULL,
  size TEXT NOT NULL DEFAULT '' CHECK (size IN ('', 's', 'm', 'l', 'w') OR kind = 'page' AND length(size) <= 1024),
  kind TEXT NOT NULL CHECK (kind IN ('widget', 'wallet', 'page')),
  item TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  tables TEXT NOT NULL DEFAULT '',
  data_version TEXT NOT NULL DEFAULT '',
  code_version TEXT NOT NULL DEFAULT '',
  signals TEXT NOT NULL DEFAULT '',
  rendered_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  error_at INTEGER NOT NULL DEFAULT 0,
  tried TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill, name, size)
);
INSERT INTO rendered_views_new (skill, name, size, kind, item, tree, tables, data_version, code_version, signals, rendered_at, error, error_at, tried)
  SELECT skill, name, size, kind, item, tree, tables, data_version, code_version, signals, rendered_at, error, error_at, tried FROM rendered_views;
DROP TABLE rendered_views;
ALTER TABLE rendered_views_new RENAME TO rendered_views;
CREATE INDEX rendered_views_item ON rendered_views (item) WHERE item != '';

-- +goose Down
CREATE TABLE rendered_views_old (
  skill TEXT NOT NULL,
  name TEXT NOT NULL,
  size TEXT NOT NULL DEFAULT '' CHECK (size IN ('', 's', 'm', 'l', 'w')),
  kind TEXT NOT NULL CHECK (kind IN ('widget', 'wallet', 'page')),
  item TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  tables TEXT NOT NULL DEFAULT '',
  data_version TEXT NOT NULL DEFAULT '',
  code_version TEXT NOT NULL DEFAULT '',
  signals TEXT NOT NULL DEFAULT '',
  rendered_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  error_at INTEGER NOT NULL DEFAULT 0,
  tried TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill, name, size)
);
INSERT INTO rendered_views_old (skill, name, size, kind, item, tree, tables, data_version, code_version, signals, rendered_at, error, error_at, tried)
  SELECT skill, name, size, kind, item, tree, tables, data_version, code_version, signals, rendered_at, error, error_at, tried FROM rendered_views
  WHERE size IN ('', 's', 'm', 'l', 'w');
DROP TABLE rendered_views;
ALTER TABLE rendered_views_old RENAME TO rendered_views;
CREATE INDEX rendered_views_item ON rendered_views (item) WHERE item != '';
