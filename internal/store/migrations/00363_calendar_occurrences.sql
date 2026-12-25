-- +goose Up
ALTER TABLE calendar_events ADD COLUMN free INTEGER NOT NULL DEFAULT 0;
ALTER TABLE calendar_events ADD COLUMN skips TEXT NOT NULL DEFAULT '';
ALTER TABLE calendar_events ADD COLUMN over_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE calendar_bookings ADD COLUMN asked_again INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE calendar_bookings DROP COLUMN asked_again;
ALTER TABLE calendar_events DROP COLUMN over_at;
ALTER TABLE calendar_events DROP COLUMN skips;
ALTER TABLE calendar_events DROP COLUMN free;
