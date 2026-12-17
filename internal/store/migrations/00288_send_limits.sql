-- +goose Up
CREATE TABLE agent_sends (
  id TEXT PRIMARY KEY,
  channel TEXT NOT NULL CHECK (channel IN ('sms', 'mail')),
  n INTEGER NOT NULL CHECK (n > 0),
  task TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL,
  back_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX agent_sends_at ON agent_sends (channel, at);
CREATE INDEX agent_sends_task ON agent_sends (task, channel, at) WHERE task != '';
CREATE TABLE task_send_limits (
  task TEXT PRIMARY KEY,
  limits TEXT NOT NULL,
  gone_at INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE owner_asks ADD COLUMN send_limit TEXT NOT NULL DEFAULT '';
ALTER TABLE runs ADD COLUMN for_task TEXT NOT NULL DEFAULT '';
UPDATE runs SET for_task = task_id WHERE task_id != '';

-- +goose Down
ALTER TABLE runs DROP COLUMN for_task;
ALTER TABLE owner_asks DROP COLUMN send_limit;
DROP TABLE task_send_limits;
DROP TABLE agent_sends;
