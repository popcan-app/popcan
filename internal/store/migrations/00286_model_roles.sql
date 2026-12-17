-- +goose Up
CREATE TABLE model_roles (
  role TEXT PRIMARY KEY,
  connection TEXT NOT NULL REFERENCES agent_connections(id) ON DELETE CASCADE,
  model TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE model_roles;
