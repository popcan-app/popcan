-- +goose Up
CREATE TABLE agentdata_policies (
  owner TEXT PRIMARY KEY,
  owner_writes INTEGER NOT NULL DEFAULT 1,
  owner_schema INTEGER NOT NULL DEFAULT 1,
  others_read INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE agentdata_policies;
