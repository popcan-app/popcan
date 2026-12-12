-- +goose Up
CREATE TABLE app_permission_choices (
  device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  package TEXT NOT NULL,
  grp TEXT NOT NULL,
  level TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (device_id, package, grp)
);
CREATE TABLE app_access_choices (
  device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
  package TEXT NOT NULL,
  name TEXT NOT NULL,
  value TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (device_id, package, name)
);
ALTER TABLE device_prefs ADD COLUMN grant_permissions TEXT NOT NULL DEFAULT 'default';

-- +goose Down
ALTER TABLE device_prefs DROP COLUMN grant_permissions;
DROP TABLE app_access_choices;
DROP TABLE app_permission_choices;
