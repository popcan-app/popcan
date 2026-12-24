-- +goose Up
ALTER TABLE device_prefs DROP COLUMN mode;
ALTER TABLE device_prefs DROP COLUMN idle_minutes;
ALTER TABLE device_prefs DROP COLUMN wake_for_push;
ALTER TABLE device_prefs DROP COLUMN wake_minutes;
ALTER TABLE devices ADD COLUMN off_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE devices ADD COLUMN off_reminded_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE backups DROP COLUMN phone_skipped;

-- +goose Down
ALTER TABLE backups ADD COLUMN phone_skipped TEXT NOT NULL DEFAULT '';
ALTER TABLE devices DROP COLUMN off_reminded_at;
ALTER TABLE devices DROP COLUMN off_at;
ALTER TABLE device_prefs ADD COLUMN wake_minutes INTEGER NOT NULL DEFAULT 3;
ALTER TABLE device_prefs ADD COLUMN wake_for_push TEXT NOT NULL DEFAULT 'every30';
ALTER TABLE device_prefs ADD COLUMN idle_minutes INTEGER NOT NULL DEFAULT 30;
ALTER TABLE device_prefs ADD COLUMN mode TEXT NOT NULL DEFAULT 'always-on';
