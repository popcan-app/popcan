-- +goose Up
ALTER TABLE tel_calls ADD COLUMN notice TEXT NOT NULL DEFAULT '';
ALTER TABLE tel_calls ADD COLUMN start_missed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tel_calls ADD COLUMN media_sides INTEGER NOT NULL DEFAULT 1;
CREATE TABLE call_notice_choices (
  id INTEGER PRIMARY KEY,
  scope TEXT NOT NULL CHECK (scope IN ('on', 'waits', 'off')),
  version INTEGER NOT NULL,
  at INTEGER NOT NULL
);
CREATE TABLE call_notice_phrase (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  sound BLOB NOT NULL,
  at INTEGER NOT NULL
);
UPDATE settings SET value = 'every' WHERE key = 'calls.record' AND value = 'true';
DELETE FROM settings WHERE key = 'calls.record' AND value = 'false';
DELETE FROM settings WHERE key = 'calls.keepDays' AND value NOT IN ('1', '7', '30', '90');
DELETE FROM settings WHERE key = 'calls.storageMiB';

-- +goose Down
DROP TABLE call_notice_phrase;
DROP TABLE call_notice_choices;
ALTER TABLE tel_calls DROP COLUMN media_sides;
ALTER TABLE tel_calls DROP COLUMN start_missed;
ALTER TABLE tel_calls DROP COLUMN notice;
