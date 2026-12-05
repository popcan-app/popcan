-- +goose Up
CREATE TABLE link_exports (
  recipient TEXT PRIMARY KEY,
  seed BLOB NOT NULL,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE link_exports;
