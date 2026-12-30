-- +goose Up
ALTER TABLE server_app_setups ADD COLUMN own INTEGER NOT NULL DEFAULT 0 CHECK (own IN (0, 1));
ALTER TABLE server_app_setups ADD COLUMN wished INTEGER NOT NULL DEFAULT 0 CHECK (wished IN (0, 1));
ALTER TABLE server_app_setups ADD COLUMN step TEXT NOT NULL DEFAULT '' CHECK (step IN ('', 'signin', 'copy', 'end'));
ALTER TABLE server_app_setups ADD COLUMN handed TEXT NOT NULL DEFAULT '';
ALTER TABLE server_app_setups ADD COLUMN pages INTEGER NOT NULL DEFAULT 0;
