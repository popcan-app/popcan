-- +goose Up
ALTER TABLE runs ADD COLUMN params TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE runs DROP COLUMN params;
