-- name: StashSlots :many
SELECT * FROM stash_slots ORDER BY lower(title), key, profile LIMIT 2000;

-- name: StashSlotGet :one
SELECT * FROM stash_slots WHERE key = ? AND profile = ?;

-- name: StashSlotAdd :execrows
INSERT INTO stash_slots (key, profile, kind, title, fields, apps, sites, skills, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (key, profile) DO NOTHING;

-- name: StashSlotDescribe :exec
UPDATE stash_slots SET kind = ?, title = ?, fields = ?, apps = ?, sites = ?, skills = ?, updated_at = ? WHERE key = ? AND profile = ?;

-- name: StashSlotLink :execrows
UPDATE stash_slots SET entry_id = ?, updated_at = ? WHERE key = ? AND profile = ?;

-- name: StashSlotDrop :exec
DELETE FROM stash_slots WHERE key = ? AND profile = ? AND entry_id IS NULL;
