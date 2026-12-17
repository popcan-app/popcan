-- +goose Up
CREATE TABLE weather_cache (
  place TEXT PRIMARY KEY,
  body TEXT NOT NULL,
  modified TEXT NOT NULL DEFAULT '',
  fetched_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE weather_cache;
