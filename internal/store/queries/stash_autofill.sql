-- name: StashAutofillList :many
SELECT id, name, username, email, sites, apps, unplaced, access, no_clients, has_password, has_code, ref, by_kind FROM stash_entries
WHERE kind = 'login' AND own = 0 AND deleted_at = 0 AND joined_into = ''
  AND (has_password = 1 OR has_code = 1 OR passkeys = 0)
ORDER BY updated_at DESC, id
LIMIT ?;

-- name: StashAppCerts :many
SELECT entry_id, target, cert FROM stash_app_certs WHERE entry_id IN (sqlc.slice(ids));

-- name: StashBindAppCert :exec
INSERT INTO stash_app_certs (entry_id, target, cert) VALUES (?, ?, ?)
ON CONFLICT (entry_id, target) DO NOTHING;

-- name: StashGiveEnd :exec
UPDATE stash_history SET change = sqlc.arg(change), summary = sqlc.arg(summary) WHERE id IN (sqlc.slice(ids)) AND change = 'give';

-- name: StashFilledSince :many
SELECT h.entry_id, CAST(MAX(h.at) AS INTEGER) AS at FROM stash_history h JOIN stash_entries e ON e.id = h.entry_id
WHERE e.kind = 'login' AND (h.change = 'give' OR h.summary = sqlc.arg(filled) OR h.summary = sqlc.arg(typed)) AND h.used LIKE '%password%' AND h.at >= sqlc.arg(since)
GROUP BY h.entry_id;
