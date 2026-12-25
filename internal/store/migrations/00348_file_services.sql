-- +goose Up
ALTER TABLE mcp_services ADD COLUMN module TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_services ADD COLUMN checked_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mcp_services ADD COLUMN check_run TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_services ADD COLUMN check_error TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_services ADD COLUMN check_next INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE mcp_services DROP COLUMN check_next;
ALTER TABLE mcp_services DROP COLUMN check_error;
ALTER TABLE mcp_services DROP COLUMN check_run;
ALTER TABLE mcp_services DROP COLUMN checked_at;
ALTER TABLE mcp_services DROP COLUMN module;
