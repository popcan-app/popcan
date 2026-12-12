-- +goose Up
ALTER TABLE tasks ADD COLUMN agent TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN agent_label TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN agent_connection TEXT NOT NULL DEFAULT '';
CREATE INDEX tasks_agent ON tasks (agent) WHERE agent != '';
ALTER TABLE inbox_items ADD COLUMN task_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE inbox_items DROP COLUMN task_id;
DROP INDEX tasks_agent;
ALTER TABLE tasks DROP COLUMN agent_connection;
ALTER TABLE tasks DROP COLUMN agent_label;
ALTER TABLE tasks DROP COLUMN agent;
