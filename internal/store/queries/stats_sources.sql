-- name: StatsBackups :one
SELECT
  EXISTS (SELECT 1 FROM backup_items m WHERE m.thing IN ('popcan', 'phone') AND m.status = 'done' AND m.finished_at >= sqlc.arg(since)) AS made,
  EXISTS (SELECT 1 FROM backup_items f WHERE f.thing IN ('popcan', 'phone') AND f.status = 'failed' AND f.trigger = 'schedule' AND f.finished_at >= sqlc.arg(since)) AS failed;

-- name: StatsBackupPlaces :many
SELECT DISTINCT a.place FROM backup_spots s JOIN backup_areas a ON a.id = s.area_id
WHERE a.thing IN ('popcan', 'phone') AND s.state = 'done' AND s.at >= ?;

-- name: StatsNumbers :one
SELECT
  EXISTS (SELECT 1 FROM tel_messages m WHERE m.blocked_reason = '' AND m.at >= sqlc.arg(since)) AS sms,
  EXISTS (SELECT 1 FROM tel_calls c WHERE c.blocked_reason = '' AND c.at >= sqlc.arg(since)) AS calls;
