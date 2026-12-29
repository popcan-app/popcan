-- +goose Up
UPDATE device_prefs SET keyboard_mode = 'passthrough' WHERE keyboard_mode = 'device';
