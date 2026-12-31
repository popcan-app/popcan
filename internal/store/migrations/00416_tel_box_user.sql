-- +goose Up
ALTER TABLE tel_boxes ADD COLUMN own_uid TEXT NOT NULL DEFAULT '';

CREATE TABLE tel_box_user (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  name TEXT NOT NULL
) STRICT;
