-- +goose Up
CREATE TABLE server_app_page_ports (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  service TEXT NOT NULL,
  port INTEGER NOT NULL UNIQUE CHECK (port > 0),
  PRIMARY KEY (app, service)
) STRICT;

ALTER TABLE server_apps ADD COLUMN steps_seen_at INTEGER NOT NULL DEFAULT 0;
