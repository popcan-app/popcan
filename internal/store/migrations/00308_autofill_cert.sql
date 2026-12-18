-- +goose Up
CREATE TABLE stash_app_certs (
  entry_id TEXT NOT NULL REFERENCES stash_entries (id) ON DELETE CASCADE,
  target TEXT NOT NULL,
  cert TEXT NOT NULL,
  PRIMARY KEY (entry_id, target)
);

-- +goose Down
DROP TABLE stash_app_certs;
