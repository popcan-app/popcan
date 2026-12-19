-- +goose Up
CREATE TABLE caption_usage (
  day TEXT PRIMARY KEY,
  seconds REAL NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE caption_usage;
