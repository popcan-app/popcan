-- +goose Up
ALTER TABLE module_sources ADD COLUMN ran_with TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE module_sources DROP COLUMN ran_with;
