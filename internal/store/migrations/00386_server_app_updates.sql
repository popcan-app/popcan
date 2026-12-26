-- +goose Up
ALTER TABLE server_apps ADD COLUMN updates_alone INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_app_versions ADD COLUMN notes TEXT NOT NULL DEFAULT '';
