-- +goose Up
CREATE TABLE device_prefs (
  device_id TEXT PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
  mode TEXT NOT NULL DEFAULT 'always-on',
  idle_minutes INTEGER NOT NULL DEFAULT 30,
  keyboard_mode TEXT NOT NULL DEFAULT 'device',
  camera TEXT NOT NULL DEFAULT 'back',
  camera_mode TEXT NOT NULL DEFAULT 'test-card',
  updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE device_prefs;
