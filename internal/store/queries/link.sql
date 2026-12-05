-- name: LinkDocumentGet :one
SELECT * FROM link_documents WHERE kind = ?;

-- name: LinkDocumentPut :exec
INSERT INTO link_documents (kind, version, raw, fetched_at) VALUES (?, ?, ?, ?)
ON CONFLICT (kind) DO UPDATE SET version = excluded.version, raw = excluded.raw, fetched_at = excluded.fetched_at;

-- name: LinkDocumentsClear :exec
DELETE FROM link_documents;

-- name: LinkNewsRead :exec
INSERT INTO link_news_read (id, read_at) VALUES (?, ?) ON CONFLICT (id) DO NOTHING;

-- name: LinkNewsReadList :many
SELECT id FROM link_news_read ORDER BY id LIMIT 1000;

-- name: LinkNewsReadPrune :exec
DELETE FROM link_news_read WHERE read_at < ?;
