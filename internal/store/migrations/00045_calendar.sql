-- +goose Up
CREATE TABLE calendar_events (
  id TEXT PRIMARY KEY,
  calendar TEXT NOT NULL,
  title TEXT NOT NULL,
  location TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  starts_at INTEGER NOT NULL,
  ends_at INTEGER NOT NULL,
  all_day INTEGER NOT NULL DEFAULT 0,
  rrule TEXT NOT NULL DEFAULT '',
  uid TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT 'local',
  device TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX calendar_events_range ON calendar_events (starts_at, ends_at);
CREATE INDEX calendar_events_rrule ON calendar_events (rrule, starts_at) WHERE rrule != '';
CREATE UNIQUE INDEX calendar_events_uid ON calendar_events (source, device, uid) WHERE uid != '';

-- +goose Down
DROP TABLE calendar_events;
