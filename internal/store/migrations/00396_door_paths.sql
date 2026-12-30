-- +goose Up
CREATE TABLE door_paths (
  app TEXT NOT NULL REFERENCES server_apps (id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  path TEXT NOT NULL,
  PRIMARY KEY (app, name, path)
);
