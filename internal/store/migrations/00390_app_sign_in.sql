-- +goose Up
ALTER TABLE server_apps ADD COLUMN card_refused_at INTEGER NOT NULL DEFAULT 0;
