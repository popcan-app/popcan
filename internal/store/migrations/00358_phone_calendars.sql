-- +goose Up
CREATE TABLE phone_calendars (
  key TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  account TEXT NOT NULL,
  gap TEXT NOT NULL DEFAULT '' CHECK (gap IN ('', 'unread', 'off', 'events')),
  left_out INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE calendar_events ADD COLUMN phone_calendar TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE calendar_events DROP COLUMN phone_calendar;
DROP TABLE phone_calendars;
