-- +goose Up
ALTER TABLE device_prefs ADD COLUMN wake_for_push TEXT NOT NULL DEFAULT 'every30';
ALTER TABLE device_prefs ADD COLUMN wake_minutes INTEGER NOT NULL DEFAULT 3;

-- +goose Down
ALTER TABLE device_prefs DROP COLUMN wake_minutes;
ALTER TABLE device_prefs DROP COLUMN wake_for_push;
