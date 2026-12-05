-- +goose Up
ALTER TABLE contacts ADD COLUMN labels TEXT NOT NULL DEFAULT '[]';
ALTER TABLE contacts ADD COLUMN version INTEGER NOT NULL DEFAULT 1;

CREATE TABLE contact_sync (
  device TEXT NOT NULL,
  contact_id TEXT NOT NULL,
  local_id TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (device, contact_id)
);
CREATE INDEX contact_sync_local ON contact_sync (device, local_id) WHERE local_id != '';
CREATE INDEX contact_sync_contact ON contact_sync (contact_id);

CREATE TABLE contact_sync_devices (
  device TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 1,
  listed INTEGER NOT NULL DEFAULT 0,
  dirty_at INTEGER NOT NULL DEFAULT 0,
  synced_at INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE contact_sync_devices;
DROP TABLE contact_sync;
ALTER TABLE contacts DROP COLUMN version;
ALTER TABLE contacts DROP COLUMN labels;
