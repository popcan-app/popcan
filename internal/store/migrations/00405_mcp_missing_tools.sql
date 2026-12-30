-- +goose Up
ALTER TABLE mcp_server_tools ADD COLUMN missing_since INTEGER NOT NULL DEFAULT 0;
