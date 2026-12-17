-- +goose Up
ALTER TABLE widgets ADD COLUMN state TEXT NOT NULL DEFAULT '';
ALTER TABLE widgets ADD COLUMN rev INTEGER NOT NULL DEFAULT 0;
CREATE TABLE widget_taps (
  id TEXT PRIMARY KEY,
  widget_id TEXT NOT NULL,
  key TEXT NOT NULL,
  sum TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('done', 'answered', 'started', 'waiting', 'denied', 'failed', 'lost')),
  ref TEXT NOT NULL DEFAULT '',
  run_id TEXT NOT NULL DEFAULT '',
  item TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '',
  tree TEXT NOT NULL DEFAULT '',
  change TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  UNIQUE (widget_id, key)
);
CREATE INDEX widget_taps_at ON widget_taps (at);
CREATE INDEX widget_taps_run ON widget_taps (run_id) WHERE run_id != '';
CREATE INDEX widget_taps_open ON widget_taps (status) WHERE status IN ('started', 'waiting');

-- +goose Down
DROP TABLE widget_taps;
ALTER TABLE widgets DROP COLUMN rev;
ALTER TABLE widgets DROP COLUMN state;
