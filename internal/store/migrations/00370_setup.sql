-- +goose Up
ALTER TABLE setup_tokens ADD COLUMN used_at INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE setup_tokens DROP COLUMN used_at;
