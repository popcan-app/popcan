-- +goose Up
ALTER TABLE owner_asks ADD COLUMN follows TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN outside TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE tasks DROP COLUMN outside;
ALTER TABLE owner_asks DROP COLUMN follows;
