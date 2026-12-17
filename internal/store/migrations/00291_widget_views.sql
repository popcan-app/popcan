-- +goose Up
ALTER TABLE widgets ADD COLUMN sizes TEXT NOT NULL DEFAULT '';
ALTER TABLE widgets ADD COLUMN view_error TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE widgets DROP COLUMN view_error;
ALTER TABLE widgets DROP COLUMN sizes;
