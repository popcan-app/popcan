-- +goose Up
-- What an automation opened on the phone, to close it when the automation is over. A chain is everything one automation
-- does in one go, with its waits and repairs. before is what was open when it began, as a JSON list of package or
-- package@user, null when that is not known. displays are those it used.
CREATE TABLE app_chains (
  chain TEXT PRIMARY KEY,
  chat TEXT NOT NULL DEFAULT '',
  before TEXT NOT NULL,
  displays TEXT NOT NULL
) STRICT;
-- over_at is 0 while the automation goes on.
CREATE TABLE opened_apps (
  app TEXT PRIMARY KEY,
  chain TEXT NOT NULL,
  over_at INTEGER NOT NULL DEFAULT 0
) STRICT;
ALTER TABLE tasks ADD COLUMN leave_open INTEGER NOT NULL DEFAULT 0;
