-- name: StashAutofillList :many
SELECT id, kind, name, username, sites, apps FROM stash_entries
WHERE kind IN ('password', 'otp')
ORDER BY updated_at DESC, id
LIMIT ?;

-- name: StashAppCerts :many
SELECT entry_id, target, cert FROM stash_app_certs WHERE entry_id IN (sqlc.slice(ids));

-- name: StashBindAppCert :exec
INSERT INTO stash_app_certs (entry_id, target, cert) VALUES (?, ?, ?)
ON CONFLICT (entry_id, target) DO NOTHING;
