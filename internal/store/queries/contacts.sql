-- name: ContactInsert :exec
INSERT INTO contacts (id, name, sort_key, search, given, family, org, title, note, birthday, phones, emails, addresses, labels, favorite, uid, source, device, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ContactUpdate :exec
UPDATE contacts SET name = ?, sort_key = ?, search = ?, given = ?, family = ?, org = ?, title = ?, note = ?, birthday = ?, phones = ?, emails = ?, addresses = ?, labels = ?, favorite = ?, updated_at = ?, version = version + 1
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
  AND (CAST(sqlc.arg(scoped) AS INTEGER) = 0 OR favorite = 1
    OR EXISTS (SELECT 1 FROM json_each(contacts.labels) l WHERE instr(CAST(sqlc.arg(shared) AS TEXT), char(10) || l.value || char(10)) > 0))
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

-- name: ContactCountScoped :one
SELECT COUNT(*) FROM contacts
WHERE favorite = 1
  OR EXISTS (SELECT 1 FROM json_each(contacts.labels) l WHERE instr(CAST(sqlc.arg(shared) AS TEXT), char(10) || l.value || char(10)) > 0);

-- name: ContactSyncGet :one
SELECT * FROM contact_sync WHERE device = ? AND contact_id = ?;

-- name: ContactSyncByLocal :one
SELECT * FROM contact_sync WHERE device = ? AND local_id = ? AND local_id != '' LIMIT 1;

-- name: ContactSyncPut :exec
INSERT INTO contact_sync (device, contact_id, local_id, version) VALUES (?, ?, ?, ?)
ON CONFLICT (device, contact_id) DO UPDATE SET local_id = CASE WHEN excluded.local_id != '' THEN excluded.local_id ELSE contact_sync.local_id END, version = excluded.version;

-- name: ContactSyncDelete :exec
DELETE FROM contact_sync WHERE device = ? AND contact_id = ?;

-- name: ContactSyncClear :exec
DELETE FROM contact_sync WHERE device = ?;

-- name: ContactSyncOutgoing :many
SELECT c.* FROM contacts c
LEFT JOIN contact_sync s ON s.device = sqlc.arg(device) AND s.contact_id = c.id
WHERE s.contact_id IS NULL OR s.version != c.version
ORDER BY c.id
LIMIT sqlc.arg(lim);

-- name: ContactSyncGone :many
SELECT s.contact_id FROM contact_sync s
LEFT JOIN contacts c ON c.id = s.contact_id
WHERE s.device = ? AND c.id IS NULL
ORDER BY s.contact_id
LIMIT ?;

-- name: ContactSyncDevicesOf :many
SELECT device FROM contact_sync WHERE contact_id = ? AND local_id != '' ORDER BY device;

-- name: ContactSyncCounts :many
SELECT device, COUNT(*) AS n FROM contact_sync WHERE local_id != '' GROUP BY device ORDER BY device;

-- name: ContactSyncCount :one
SELECT COUNT(*) FROM contact_sync WHERE device = ? AND local_id != '';

-- name: ContactSyncDeviceGet :one
SELECT * FROM contact_sync_devices WHERE device = ?;

-- name: ContactSyncDeviceList :many
SELECT * FROM contact_sync_devices ORDER BY device;

-- name: ContactSyncDeviceEnsure :exec
INSERT INTO contact_sync_devices (device) VALUES (?) ON CONFLICT (device) DO NOTHING;

-- name: ContactSyncDeviceEnable :exec
UPDATE contact_sync_devices SET enabled = ? WHERE device = ?;

-- name: ContactSyncDeviceListed :exec
UPDATE contact_sync_devices SET listed = ? WHERE device = ?;

-- name: ContactSyncDeviceDirty :exec
UPDATE contact_sync_devices SET dirty_at = MAX(dirty_at, sqlc.arg(dirty_at)) WHERE device = sqlc.arg(device);

-- name: ContactSyncDeviceDone :exec
UPDATE contact_sync_devices SET synced_at = sqlc.arg(synced_at), error = sqlc.arg(error), dirty_at = CASE WHEN sqlc.arg(error) = '' AND dirty_at = sqlc.arg(seen) THEN 0 ELSE dirty_at END WHERE device = sqlc.arg(device);

-- name: ContactAuditAdd :exec
INSERT INTO contact_audit (at, actor_kind, actor_id, action, target, count) VALUES (?, ?, ?, ?, ?, ?);

-- name: ContactAuditTrim :exec
DELETE FROM contact_audit WHERE id <= (SELECT MAX(id) FROM contact_audit) - CAST(sqlc.arg(keep) AS INTEGER);

-- name: ContactAuditList :many
SELECT * FROM contact_audit WHERE id < sqlc.arg(before) ORDER BY id DESC LIMIT sqlc.arg(lim);
