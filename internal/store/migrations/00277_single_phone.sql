-- +goose Up
DROP TABLE IF EXISTS servers;

CREATE TEMP TABLE _phone_src (id TEXT PRIMARY KEY);
INSERT INTO _phone_src (id)
SELECT id FROM devices
ORDER BY CASE WHEN id = 'phone' THEN 0 ELSE 1 END, created_at ASC, id ASC
LIMIT 1;

INSERT OR IGNORE INTO devices (id, name, kind, state, cpu_millis, memory_mib, identity, sidecar_token, created_at, updated_at, peer_uid)
SELECT 'phone', name, 'phone', state, cpu_millis, memory_mib, identity, sidecar_token, created_at, updated_at, peer_uid
FROM devices
WHERE id IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO device_prefs (device_id, mode, idle_minutes, keyboard_mode, camera, camera_mode, grant_permissions, wake_for_push, wake_minutes, updated_at)
SELECT 'phone', mode, idle_minutes, keyboard_mode, camera, camera_mode, grant_permissions, wake_for_push, wake_minutes, updated_at
FROM device_prefs WHERE device_id IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO app_permission_choices (device_id, package, grp, level, at)
SELECT 'phone', package, grp, level, at
FROM app_permission_choices WHERE device_id IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO app_access_choices (device_id, package, name, value, at)
SELECT 'phone', package, name, value, at
FROM app_access_choices WHERE device_id IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO device_extras (device, extra, want, consent, error, updated_at, seq)
SELECT 'phone', extra, want, consent, error, updated_at, seq
FROM device_extras WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO device_ca (device, cert_pem, key_pem, created_at)
SELECT 'phone', cert_pem, key_pem, created_at
FROM device_ca WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO device_net (device, token, generation, applied, error, warnings, applied_at)
SELECT 'phone', token, generation, applied, error, warnings, applied_at
FROM device_net WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO app_exits (device, package, exit, updated_at)
SELECT 'phone', package, exit, updated_at
FROM app_exits WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO traffic_policies (device, package, mode, consent, updated_at)
SELECT 'phone', package, mode, consent, updated_at
FROM traffic_policies WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO app_policies (device, package, agents_blocked, updated_at)
SELECT 'phone', package, agents_blocked, updated_at
FROM app_policies WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO device_packages (device, package, signers, enabled, seen_at)
SELECT 'phone', package, signers, enabled, seen_at
FROM device_packages WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO contact_sync (device, contact_id, local_id, version)
SELECT 'phone', contact_id, local_id, version
FROM contact_sync WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO contact_sync_devices (device, enabled, listed, dirty_at, synced_at, error)
SELECT 'phone', enabled, listed, dirty_at, synced_at, error
FROM contact_sync_devices WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO inbox_device_mutes (device_id, created_at)
SELECT 'phone', created_at
FROM inbox_device_mutes WHERE device_id IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO notification_seen (device_id, key, hash, seen_at)
SELECT 'phone', key, hash, seen_at
FROM notification_seen WHERE device_id IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO dns_daily (day, device, domain, queries, blocked)
SELECT day, 'phone', domain, queries, blocked
FROM dns_daily WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO dns_hourly (day, hour, device, queries, blocked, total_ms)
SELECT day, hour, 'phone', queries, blocked, total_ms
FROM dns_hourly WHERE device IN (SELECT id FROM _phone_src);

INSERT OR IGNORE INTO net_daily (day, device, exit, bytes, connections)
SELECT day, 'phone', exit, bytes, connections
FROM net_daily WHERE device IN (SELECT id FROM _phone_src);

DELETE FROM device_extras WHERE device <> 'phone';
DELETE FROM device_ca WHERE device <> 'phone';
DELETE FROM device_net WHERE device <> 'phone';
DELETE FROM app_exits WHERE device <> 'phone';
DELETE FROM traffic_policies WHERE device <> 'phone';
DELETE FROM app_policies WHERE device <> 'phone';
DELETE FROM device_packages WHERE device <> 'phone';
DELETE FROM contact_sync WHERE device <> 'phone';
DELETE FROM contact_sync_devices WHERE device <> 'phone';
DELETE FROM inbox_device_mutes WHERE device_id <> 'phone';
DELETE FROM notification_seen WHERE device_id <> 'phone';
DELETE FROM dns_daily WHERE device <> 'phone';
DELETE FROM dns_hourly WHERE device <> 'phone';
DELETE FROM net_daily WHERE device <> 'phone';
DELETE FROM devices WHERE id <> 'phone';
UPDATE devices SET kind = 'phone' WHERE id = 'phone';

CREATE TABLE app_image_index_new (
  package TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  path TEXT NOT NULL,
  size INTEGER NOT NULL,
  mtime INTEGER NOT NULL,
  format TEXT NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  start INTEGER NOT NULL,
  hashes BLOB,
  PRIMARY KEY (package, user_id, path)
);
INSERT OR IGNORE INTO app_image_index_new (package, user_id, path, size, mtime, format, width, height, start, hashes)
SELECT package, 0, path, size, mtime, format, width, height, start, hashes FROM app_image_index
WHERE device IN (SELECT id FROM _phone_src);
DROP TABLE app_image_index;
ALTER TABLE app_image_index_new RENAME TO app_image_index;

CREATE TABLE app_image_scans_new (
  package TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  listed_at INTEGER NOT NULL,
  full_at INTEGER NOT NULL,
  PRIMARY KEY (package, user_id)
);
INSERT OR IGNORE INTO app_image_scans_new (package, user_id, listed_at, full_at)
SELECT package, 0, listed_at, full_at FROM app_image_scans
WHERE device IN (SELECT id FROM _phone_src);
DROP TABLE app_image_scans;
ALTER TABLE app_image_scans_new RENAME TO app_image_scans;

DROP TABLE _phone_src;

ALTER TABLE tasks ADD COLUMN profile INTEGER NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN profile INTEGER NOT NULL DEFAULT 0;
ALTER TABLE wallet_items ADD COLUMN profile INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE wallet_items DROP COLUMN profile;
ALTER TABLE runs DROP COLUMN profile;
ALTER TABLE tasks DROP COLUMN profile;

CREATE TABLE app_image_scans_old (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  listed_at INTEGER NOT NULL,
  full_at INTEGER NOT NULL,
  PRIMARY KEY (device, package)
);
INSERT OR IGNORE INTO app_image_scans_old (device, package, listed_at, full_at)
SELECT 'phone', package, listed_at, full_at FROM app_image_scans WHERE user_id = 0;
DROP TABLE app_image_scans;
ALTER TABLE app_image_scans_old RENAME TO app_image_scans;

CREATE TABLE app_image_index_old (
  device TEXT NOT NULL,
  package TEXT NOT NULL,
  path TEXT NOT NULL,
  size INTEGER NOT NULL,
  mtime INTEGER NOT NULL,
  format TEXT NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  start INTEGER NOT NULL,
  hashes BLOB,
  PRIMARY KEY (device, package, path)
);
INSERT OR IGNORE INTO app_image_index_old (device, package, path, size, mtime, format, width, height, start, hashes)
SELECT 'phone', package, path, size, mtime, format, width, height, start, hashes FROM app_image_index WHERE user_id = 0;
DROP TABLE app_image_index;
ALTER TABLE app_image_index_old RENAME TO app_image_index;

CREATE TABLE IF NOT EXISTS servers (
  id INTEGER PRIMARY KEY,
  public_key TEXT NOT NULL,
  secret_key BLOB NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  endpoint TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
