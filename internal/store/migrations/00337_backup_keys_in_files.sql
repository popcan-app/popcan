-- +goose Up
DROP TABLE backup_key;
DELETE FROM backups WHERE device = '' AND key_id = '' AND status = 'done';

-- +goose Down
CREATE TABLE backup_key (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  key_id TEXT NOT NULL,
  public_key BLOB NOT NULL,
  created_at INTEGER NOT NULL
);
