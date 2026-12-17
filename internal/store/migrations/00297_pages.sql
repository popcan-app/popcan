-- +goose Up
CREATE TABLE rendered_views_new (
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
INSERT INTO rendered_views_new (skill, name, size, kind, item, tree, tables, data_version, code_version, rendered_at, error, error_at, tried)
  SELECT skill, name, size, kind, item, tree, tables, data_version, code_version, rendered_at, error, error_at, tried FROM rendered_views;
DROP TABLE rendered_views;
ALTER TABLE rendered_views_new RENAME TO rendered_views;
CREATE INDEX rendered_views_item ON rendered_views (item) WHERE item != '';

CREATE TABLE page_taps (
  id TEXT PRIMARY KEY,
  skill TEXT NOT NULL,
  page TEXT NOT NULL,
  key TEXT NOT NULL,
  action TEXT NOT NULL,
  sum TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('done', 'started', 'waiting', 'denied', 'failed', 'lost', 'asked')),
  ref TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  item TEXT NOT NULL DEFAULT '',
  chat TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  UNIQUE (skill, page, key)
);
CREATE INDEX page_taps_at ON page_taps (at);
CREATE INDEX page_taps_run ON page_taps (run_id) WHERE run_id != '';
CREATE INDEX page_taps_open ON page_taps (status) WHERE status IN ('started', 'waiting');

ALTER TABLE agentdata_policies DROP COLUMN others_read;

-- +goose Down
ALTER TABLE agentdata_policies ADD COLUMN others_read INTEGER NOT NULL DEFAULT 0;
DROP TABLE page_taps;
DELETE FROM rendered_views WHERE kind = 'page';
ALTER TABLE rendered_views DROP COLUMN signals;
