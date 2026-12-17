-- +goose Up
ALTER TABLE tasks ADD COLUMN hook TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN source_key TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN rest_until INTEGER NOT NULL DEFAULT 0;
CREATE INDEX tasks_source ON tasks (source) WHERE source != '';

CREATE TABLE task_events (
  task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
  event_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('queued', 'started', 'dropped')),
  payload TEXT NOT NULL DEFAULT '',
  chain INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (task_id, event_id)
);
CREATE INDEX task_events_state ON task_events (state, at);
CREATE INDEX task_events_started ON task_events (started_at) WHERE started_at > 0;

CREATE TABLE task_snapshots (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  owner TEXT NOT NULL,
  run_id TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX task_snapshots_owner ON task_snapshots (owner, id);

ALTER TABLE runs ADD COLUMN event TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_chats ADD COLUMN event TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_chats ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE device_packages ADD COLUMN version_code INTEGER NOT NULL DEFAULT 0;
ALTER TABLE device_packages ADD COLUMN version_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE device_packages DROP COLUMN version_name;
ALTER TABLE device_packages DROP COLUMN version_code;
ALTER TABLE agent_chats DROP COLUMN model;
ALTER TABLE agent_chats DROP COLUMN event;
ALTER TABLE runs DROP COLUMN event;
DROP TABLE task_snapshots;
DROP TABLE task_events;
DROP INDEX tasks_source;
ALTER TABLE tasks DROP COLUMN rest_until;
ALTER TABLE tasks DROP COLUMN model;
ALTER TABLE tasks DROP COLUMN source_key;
ALTER TABLE tasks DROP COLUMN source;
ALTER TABLE tasks DROP COLUMN hook;
