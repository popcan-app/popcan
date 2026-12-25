-- +goose Up
ALTER TABLE calendar_events ADD COLUMN zone TEXT NOT NULL DEFAULT '';

CREATE TABLE calendar_bookings (
  id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  title TEXT NOT NULL,
  name TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  zone TEXT NOT NULL,
  starts_at INTEGER NOT NULL,
  ends_at INTEGER NOT NULL,
  gap INTEGER NOT NULL DEFAULT 0,
  all_day_free INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL CHECK (status IN ('requested', 'booked', 'declined', 'cancelled')),
  event_id TEXT NOT NULL DEFAULT '',
  item_id TEXT NOT NULL DEFAULT '',
  key_hash TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE INDEX calendar_bookings_time ON calendar_bookings (status, starts_at);
CREATE INDEX calendar_bookings_owner ON calendar_bookings (owner, created_at);

-- +goose Down
DROP TABLE calendar_bookings;
ALTER TABLE calendar_events DROP COLUMN zone;
