-- +goose Up
ALTER TABLE mail_folders ADD COLUMN missing INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE mail_folders DROP COLUMN missing;
