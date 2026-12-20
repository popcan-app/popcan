-- +goose Up
ALTER TABLE mcp_server_tools ADD COLUMN title TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE mcp_server_tools DROP COLUMN title;
