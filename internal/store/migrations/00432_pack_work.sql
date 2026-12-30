-- +goose Up
CREATE TABLE pack_work (
  pack TEXT NOT NULL, kind TEXT NOT NULL, about TEXT NOT NULL, files BLOB NOT NULL,
  PRIMARY KEY (pack, kind)
) STRICT;
