-- +goose Up
CREATE TABLE public_pages (
  name TEXT PRIMARY KEY,
  version TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  functions TEXT NOT NULL,
  bookings TEXT NOT NULL,
  shared TEXT NOT NULL,
  browser TEXT NOT NULL,
  server TEXT NOT NULL,
  built_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE public_pages;
