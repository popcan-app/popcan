-- name: AppEventAdd :one
INSERT INTO app_events (at, until, app, action, kind, actor, label, work, task, chat, run, code, started_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id;

-- name: AppEventTouch :execrows
UPDATE app_events SET until = sqlc.arg(until) WHERE id = sqlc.arg(id) AND until <= sqlc.arg(until);

-- name: AppEventLastUse :one
SELECT * FROM app_events WHERE app = ? AND action = 'used' ORDER BY until DESC, id DESC LIMIT 1;

-- name: AppEventList :many
SELECT * FROM app_events
WHERE app = sqlc.arg(app) AND (at < sqlc.arg(at) OR (at = sqlc.arg(at) AND id < sqlc.arg(id)))
ORDER BY at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: AppEventLastUses :many
SELECT app, CAST(MAX(until) AS INTEGER) AS until, kind, label FROM app_events WHERE action = 'used' GROUP BY app ORDER BY app LIMIT 5000;

-- name: AppEventPrune :execrows
DELETE FROM app_events WHERE at < ?;

-- name: AppEventCap :execrows
DELETE FROM app_events WHERE id <= (SELECT id FROM app_events ORDER BY id DESC LIMIT 1 OFFSET ?);

-- name: AuditOfApp :many
SELECT * FROM audit
WHERE target = sqlc.arg(target) AND target != '' AND detail LIKE '2%' AND action IN (
    'devices-apps-launch', 'devices-apps-stop', 'devices-apps-clear-data', 'devices-apps-clear-cache', 'devices-packages-uninstall',
    'devices-apps-enabled-set', 'devices-apps-permissions-set', 'devices-apps-access-set', 'devices-apps-policy-set', 'devices-apps-update')
  AND (at < sqlc.arg(at) OR (at = sqlc.arg(at) AND id < sqlc.arg(id)))
ORDER BY at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: AppEventLastOpened :one
SELECT * FROM app_events WHERE app = ? AND action IN ('used', 'opened') ORDER BY until DESC, id DESC LIMIT 1;

-- name: AuditAppTouched :one
SELECT COUNT(*) FROM audit WHERE target = ? AND action IN ('devices-apps-launch', 'devices-apps-freeze') AND detail LIKE '2%' AND at >= sqlc.arg(since);
