-- +goose Up
ALTER TABLE server_app_plans ADD COLUMN pack_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE server_app_setups ADD COLUMN alone INTEGER NOT NULL DEFAULT 0 CHECK (alone IN (0, 1));
CREATE TABLE server_app_bases (
  app TEXT NOT NULL,
  version INTEGER NOT NULL,
  compose TEXT NOT NULL,
  is_now INTEGER NOT NULL CHECK (is_now IN (0, 1)),
  PRIMARY KEY (app, version)
) STRICT;
