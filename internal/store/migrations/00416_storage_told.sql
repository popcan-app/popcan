-- +goose Up
CREATE TABLE storage_told (
  notice TEXT PRIMARY KEY
) STRICT, WITHOUT ROWID;
