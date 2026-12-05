-- +goose Up
CREATE TABLE link_identity (
  slot INTEGER PRIMARY KEY CHECK (slot = 1),
  secret_id TEXT NOT NULL,
  pop_id TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE link_identity;
