-- +goose Up
ALTER TABLE runs ADD COLUMN caller_id TEXT NOT NULL DEFAULT '';
CREATE INDEX runs_caller ON runs (caller_id, queued_at);
ALTER TABLE tasks ADD COLUMN token_id TEXT NOT NULL DEFAULT '';
ALTER TABLE skill_artifacts ADD COLUMN caller_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE skill_artifacts DROP COLUMN caller_id;
ALTER TABLE tasks DROP COLUMN token_id;
DROP INDEX runs_caller;
ALTER TABLE runs DROP COLUMN caller_id;
