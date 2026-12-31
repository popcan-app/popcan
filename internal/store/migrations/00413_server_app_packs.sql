-- +goose Up
ALTER TABLE server_app_plans ADD COLUMN pack_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_app_setups ADD COLUMN alone INTEGER NOT NULL DEFAULT 0 CHECK (alone IN (0, 1));
