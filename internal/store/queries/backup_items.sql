-- name: BackupItemPut :exec
INSERT INTO backup_items (id, thing, trigger, status, created_at, finished_at, size, added, unread, parts, contents, error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET thing = excluded.thing, trigger = excluded.trigger, status = excluded.status, created_at = excluded.created_at,
  finished_at = excluded.finished_at, size = excluded.size, added = excluded.added, unread = excluded.unread, parts = excluded.parts,
  contents = excluded.contents, error = excluded.error;

-- name: BackupItemEnd :execrows
UPDATE backup_items SET status = ?, finished_at = ?, error = ? WHERE id = ?;

-- name: BackupItemsCut :execrows
UPDATE backup_items SET status = 'failed', finished_at = ?, error = 'interrupted' WHERE status = 'running';

-- name: BackupItemPin :execrows
UPDATE backup_items SET pinned = ? WHERE id = ?;

-- name: BackupItemDelete :execrows
DELETE FROM backup_items WHERE id = ?;

-- name: BackupItemsForget :execrows
DELETE FROM backup_items WHERE status = 'failed' AND pinned = 0 AND created_at < ?;

-- name: BackupItemsLost :execrows
DELETE FROM backup_items WHERE thing = ? AND status IN ('done', 'deleting') AND NOT EXISTS (SELECT 1 FROM backup_spots s WHERE s.backup_id = backup_items.id);

-- name: BackupItemGet :one
SELECT * FROM backup_items WHERE id = ?;

-- name: BackupItemPage :many
SELECT * FROM backup_items
WHERE thing = sqlc.arg(thing) AND (created_at < sqlc.arg(before_at) OR (created_at = sqlc.arg(before_at) AND id < sqlc.arg(before_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: BackupItemsDone :many
SELECT * FROM backup_items WHERE thing = ? AND status = 'done' ORDER BY created_at DESC, id DESC LIMIT ?;

-- name: BackupItemLastPlanned :one
SELECT CAST(COALESCE(MAX(created_at), 0) AS INTEGER) FROM backup_items WHERE thing = ? AND trigger = 'schedule';

-- name: BackupSpotPut :exec
INSERT INTO backup_spots (backup_id, area_id, snapshot, state, error, at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (backup_id, area_id) DO UPDATE SET snapshot = excluded.snapshot, state = excluded.state, error = excluded.error, at = excluded.at;

-- name: BackupSpotDelete :execrows
DELETE FROM backup_spots WHERE backup_id = ? AND area_id = ?;

-- name: BackupSpotsClear :exec
DELETE FROM backup_spots WHERE area_id = ?;

-- name: BackupSpotsOf :many
SELECT s.backup_id, s.area_id, s.snapshot, s.state, s.error, s.at, a.place, a.old FROM backup_spots s JOIN backup_areas a ON a.id = s.area_id
WHERE s.backup_id IN (sqlc.slice(backups)) ORDER BY s.backup_id, a.place != 'here', a.place, a.id;

-- name: BackupSpotsIn :many
SELECT * FROM backup_spots WHERE area_id = ? ORDER BY backup_id;

-- name: BackupAreaPut :exec
INSERT INTO backup_areas (id, thing, place, name, old, hint, opens_with, keeps_all, bytes, error, since, last_ok, part, parts_of, checked_at, whole_at, tried_at, tried_id, tried_error)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET thing = excluded.thing, place = excluded.place, name = excluded.name, old = excluded.old, hint = excluded.hint, opens_with = excluded.opens_with, keeps_all = excluded.keeps_all, bytes = excluded.bytes, error = excluded.error, since = excluded.since, last_ok = excluded.last_ok, part = excluded.part, parts_of = excluded.parts_of, checked_at = excluded.checked_at, whole_at = excluded.whole_at, tried_at = excluded.tried_at, tried_id = excluded.tried_id, tried_error = excluded.tried_error;

-- name: BackupAreaGet :one
SELECT * FROM backup_areas WHERE id = ?;

-- name: BackupAreas :many
SELECT a.*, CAST((SELECT COUNT(*) FROM backup_spots s WHERE s.area_id = a.id AND s.state = 'done') AS INTEGER) AS good,
  CAST((SELECT COUNT(*) FROM backup_spots s WHERE s.area_id = a.id AND s.state = 'damaged') AS INTEGER) AS damaged
FROM backup_areas a WHERE a.thing = ? ORDER BY a.place != 'here', a.place, a.old, a.id;

-- name: BackupAreaDelete :execrows
DELETE FROM backup_areas WHERE id = ?;

-- name: BackupPlanPut :exec
INSERT OR REPLACE INTO backup_plans (thing, preset, cron, keep_last, keep_daily, keep_weekly, keep_monthly, check_every, check_parts, trial_every, places)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: BackupPlanGet :one
SELECT * FROM backup_plans WHERE thing = ?;
