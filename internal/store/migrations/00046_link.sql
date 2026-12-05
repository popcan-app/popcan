-- +goose Up
CREATE TABLE link_documents (
  kind TEXT PRIMARY KEY,
  version INTEGER NOT NULL,
  raw BLOB NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE link_news_read (
  id TEXT PRIMARY KEY,
  read_at INTEGER NOT NULL
);

-- +goose Down
DROP TABLE link_news_read;
DROP TABLE link_documents;
