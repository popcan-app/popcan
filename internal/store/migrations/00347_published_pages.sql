-- +goose Up
CREATE TABLE published_pages (
  name TEXT PRIMARY KEY REFERENCES public_pages (name) ON DELETE CASCADE,
  version TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL,
  script BLOB NOT NULL,
  published_at INTEGER NOT NULL
);
CREATE TABLE page_links (
  id TEXT PRIMARY KEY,
  page TEXT NOT NULL REFERENCES published_pages (name) ON DELETE CASCADE,
  path TEXT NOT NULL DEFAULT '',
  key_hash TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0,
  CHECK ((path = '') <> (key_hash = ''))
);
CREATE INDEX page_links_page ON page_links (page);
CREATE UNIQUE INDEX page_links_path ON page_links (path) WHERE path <> '';
CREATE UNIQUE INDEX page_links_key ON page_links (key_hash) WHERE key_hash <> '';

-- +goose Down
DROP TABLE page_links;
DROP TABLE published_pages;
