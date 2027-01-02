-- +goose Up
-- What an automation opened on the phone, to close it when the automation is over. A chain is everything one automation
-- does in one go, with its waits and repairs. before is what was open when it began, as a JSON list of package or
-- package@user, null when that is not known. displays are those it used, claims the apps of another chain it opened too.
CREATE TABLE app_chains (
  chain TEXT PRIMARY KEY,
  chat TEXT NOT NULL DEFAULT '',
  before TEXT NOT NULL,
  displays TEXT NOT NULL,
  claims TEXT NOT NULL DEFAULT '[]'
) STRICT;
-- over_at is 0 while the automation goes on.
CREATE TABLE opened_apps (
  app TEXT PRIMARY KEY,
  chain TEXT NOT NULL,
  over_at INTEGER NOT NULL DEFAULT 0
) STRICT;
ALTER TABLE tasks ADD COLUMN leave_open INTEGER NOT NULL DEFAULT 0;
-- The automation a run belongs to, empty when somebody asked for it live.
ALTER TABLE runs ADD COLUMN chain TEXT NOT NULL DEFAULT '';
UPDATE runs SET chain = CASE
  WHEN caller_kind IN ('source', 'check') THEN caller_kind || ':' || caller_id
  WHEN caller_kind = 'task' AND task_id != '' THEN 'task:' || task_id
  ELSE '' END
WHERE status = 'waiting';
-- Whether somebody asked live for what the chat does now; an answer and a restart go on with the same.
ALTER TABLE agent_chats ADD COLUMN by_hand INTEGER NOT NULL DEFAULT 0;
