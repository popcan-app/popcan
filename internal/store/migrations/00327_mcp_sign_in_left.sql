-- +goose Up
ALTER TABLE mcp_server_oauth ADD COLUMN left_at TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE mcp_server_oauth DROP COLUMN left_at;
