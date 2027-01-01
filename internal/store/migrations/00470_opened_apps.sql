-- +goose Up
-- What an automation opened on the phone, to close it when the automation is over. app is package@user, over_at is 0
-- while the automation goes on. before is what was open when it began, as a JSON list of apps.
CREATE TABLE app_chains (
  chain TEXT PRIMARY KEY,
  before TEXT NOT NULL,
  displays TEXT NOT NULL DEFAULT '[]',
  started_at INTEGER NOT NULL,
  over_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE TABLE opened_apps (
  app TEXT PRIMARY KEY,
  chain TEXT NOT NULL,
  display INTEGER NOT NULL,
  opened_at INTEGER NOT NULL,
  over_at INTEGER NOT NULL DEFAULT 0
) STRICT;
ALTER TABLE tasks ADD COLUMN leave_open INTEGER NOT NULL DEFAULT 0;
