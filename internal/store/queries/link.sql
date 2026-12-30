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

-- name: LinkExportPut :exec
INSERT INTO link_exports (recipient, seed, created_at) VALUES (?, ?, ?);

-- name: LinkExportGet :one
SELECT * FROM link_exports WHERE recipient = ? AND created_at > ?;

-- name: LinkExportLatest :one
SELECT created_at FROM link_exports ORDER BY created_at DESC, recipient LIMIT 1;

-- name: LinkExportOldest :one
SELECT created_at FROM link_exports ORDER BY created_at, recipient LIMIT 1;

-- name: LinkExportPrune :exec
DELETE FROM link_exports WHERE link_exports.created_at <= sqlc.arg(before) OR link_exports.recipient NOT IN (SELECT e.recipient FROM link_exports e ORDER BY e.created_at DESC, e.recipient LIMIT 4);

-- name: LinkExportsClear :exec
DELETE FROM link_exports;

-- name: LinkDocumentDelete :exec
DELETE FROM link_documents WHERE kind = ?;

-- name: LinkIdentityGet :one
SELECT * FROM link_identity WHERE slot = 1;

-- name: LinkIdentityPut :exec
INSERT INTO link_identity (slot, secret_id, pop_id, created_at) VALUES (1, ?, ?, ?)
ON CONFLICT (slot) DO UPDATE SET secret_id = excluded.secret_id, pop_id = excluded.pop_id, created_at = excluded.created_at, words_kept_at = 0;

-- name: LinkIdentityDelete :exec
DELETE FROM link_identity;

-- name: LinkIdentityKeepWords :execrows
UPDATE link_identity SET words_kept_at = ? WHERE slot = 1;

-- name: LinkStatisticsOff :one
SELECT count(*) FROM link_statistics;

-- name: LinkStatisticsSetOff :exec
INSERT INTO link_statistics (slot, off_at) VALUES (1, ?) ON CONFLICT (slot) DO NOTHING;

-- name: LinkStatisticsSetOn :exec
DELETE FROM link_statistics;

-- name: LinkFormerPut :exec
INSERT INTO link_former (pop_id, secret_id) VALUES (?, ?) ON CONFLICT (pop_id) DO UPDATE SET secret_id = excluded.secret_id;

-- name: LinkFormerGet :one
SELECT * FROM link_former WHERE pop_id = ?;

-- name: LinkFormerList :many
SELECT * FROM link_former ORDER BY pop_id;

-- name: LinkFormerDelete :exec
DELETE FROM link_former WHERE pop_id = ?;

-- name: LinkDeletionAsk :exec
INSERT INTO link_deletions (pop_id, asked_at, sent_at) VALUES (sqlc.arg(pop_id), sqlc.arg(at), sqlc.arg(at))
ON CONFLICT (pop_id) DO UPDATE SET sent_at = excluded.sent_at, tries = 1, hold = 0;

-- name: LinkDeletionGet :one
SELECT * FROM link_deletions WHERE pop_id = ?;

-- name: LinkDeletionList :many
SELECT * FROM link_deletions ORDER BY asked_at, pop_id;

-- name: LinkDeletionTried :exec
UPDATE link_deletions SET sent_at = ?, tries = ?, hold = ? WHERE pop_id = ?;

-- name: LinkDeletionDone :exec
DELETE FROM link_deletions WHERE pop_id = ?;
