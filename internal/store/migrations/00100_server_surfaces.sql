-- +goose Up
CREATE TABLE recovery_codes (
  code_hash TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL
);

ALTER TABLE api_tokens ADD COLUMN expires_at INTEGER;

-- +goose Down
ALTER TABLE api_tokens DROP COLUMN expires_at;
DROP TABLE recovery_codes;
