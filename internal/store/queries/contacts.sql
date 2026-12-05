-- name: ContactInsert :exec
INSERT INTO contacts (id, name, sort_key, search, given, family, org, title, note, birthday, phones, emails, addresses, favorite, uid, source, device, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ContactUpdate :exec
UPDATE contacts SET name = ?, sort_key = ?, search = ?, given = ?, family = ?, org = ?, title = ?, note = ?, birthday = ?, phones = ?, emails = ?, addresses = ?, favorite = ?, updated_at = ?
WHERE id = ?;

-- name: ContactGet :one
SELECT * FROM contacts WHERE id = ?;

-- name: ContactByUID :one
SELECT * FROM contacts WHERE source = ? AND device = ? AND uid = ?;

-- name: ContactDelete :exec
DELETE FROM contacts WHERE id = ?;

-- name: ContactList :many
SELECT * FROM contacts
WHERE (CAST(sqlc.arg(q) AS TEXT) = '' OR instr(search, sqlc.arg(q)) > 0)
  AND (CAST(sqlc.arg(favorites) AS INTEGER) = 0 OR favorite = 1)
  AND (sort_key > sqlc.arg(after_key) OR (sort_key = sqlc.arg(after_key) AND id > sqlc.arg(after_id)))
ORDER BY sort_key, id
LIMIT sqlc.arg(lim);

-- name: ContactAll :many
SELECT * FROM contacts ORDER BY sort_key, id LIMIT ?;

-- name: ContactCount :one
SELECT COUNT(*) FROM contacts;

-- name: ContactDeviceIDs :many
SELECT id, uid FROM contacts WHERE source = 'device' AND device = ? ORDER BY id;

-- name: ContactDevices :many
SELECT device, COUNT(*) AS n FROM contacts WHERE source = 'device' GROUP BY device ORDER BY device;
