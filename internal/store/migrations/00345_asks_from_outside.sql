-- +goose Up
ALTER TABLE owner_asks ADD COLUMN list TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE owner_asks DROP COLUMN list;
