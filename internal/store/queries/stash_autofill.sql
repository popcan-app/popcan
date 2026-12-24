-- name: StashAutofillList :many
SELECT id, kind, name, username, sites, apps, meta FROM stash_entries
WHERE kind IN ('password', 'otp')
ORDER BY updated_at DESC, id
LIMIT ?;

-- name: StashAppCerts :many
SELECT entry_id, target, cert FROM stash_app_certs WHERE entry_id IN (sqlc.slice(ids));

-- name: StashBindAppCert :exec
INSERT INTO stash_app_certs (entry_id, target, cert) VALUES (?, ?, ?)
ON CONFLICT (entry_id, target) DO NOTHING;

-- name: StashFilledSince :many
SELECT h.entry_id, CAST(MAX(h.at) AS INTEGER) AS at FROM stash_history h JOIN stash_entries e ON e.id = h.entry_id
WHERE e.kind = 'password' AND h.summary = sqlc.arg(summary) AND h.at >= sqlc.arg(since)
GROUP BY h.entry_id;
