-- name: AppFaceList :many
SELECT * FROM app_faces ORDER BY app LIMIT 5000;

-- name: AppFaceGet :one
SELECT * FROM app_faces WHERE app = ?;

-- name: AppFacePut :exec
INSERT INTO app_faces (app, package, user, label, version_code, version_name, signers, installer, system, enabled, installed_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (app) DO UPDATE SET label = CASE excluded.label WHEN '' THEN app_faces.label ELSE excluded.label END, version_code = excluded.version_code, version_name = excluded.version_name,
  signers = excluded.signers, installer = excluded.installer, system = excluded.system, enabled = excluded.enabled, installed_at = excluded.installed_at, updated_at = excluded.updated_at;

-- name: AppFaceCopy :execrows
INSERT INTO app_faces (app, package, user, system, installed_at) VALUES (?, ?, ?, 0, ?) ON CONFLICT (app) DO NOTHING;

-- name: AppFaceColour :exec
UPDATE app_faces SET colour = ?, colour_code = ? WHERE app = ?;

-- name: AppFaceDrop :exec
DELETE FROM app_faces WHERE app = ?;

-- name: AppFaceDropPackage :exec
DELETE FROM app_faces WHERE package = ?;

-- name: AppUnread :many
SELECT sender_key, COUNT(*) AS n FROM inbox_items WHERE kind = 'notification' AND sender_key LIKE 'app:%' AND read_at = 0 AND done_at = 0 GROUP BY sender_key ORDER BY sender_key LIMIT 5000;

-- name: AppApprovalsPending :many
SELECT id, title, sender, chat, created_at FROM inbox_items WHERE kind = 'approval' AND status = 'pending' AND asker = ? AND chat != '' AND expires_at > ? ORDER BY created_at, id LIMIT 500;

-- name: AppSignInsPending :many
SELECT id, item, app, who, label, created_at FROM signin_requests WHERE app != '' AND status = 'pending' AND expires_at > ? ORDER BY created_at, id LIMIT 500;

-- name: AppJobsFromFiles :many
SELECT app, version_code FROM app_jobs AS j
WHERE kind = 'file' AND status = 'done' AND reason = '' AND NOT EXISTS (
    SELECT 1 FROM app_jobs AS n
    WHERE n.app = j.app AND n.status = 'done' AND n.reason = '' AND (n.finished_at > j.finished_at OR (n.finished_at = j.finished_at AND n.id > j.id))
)
ORDER BY app LIMIT 500;

-- name: AppJobLastDone :one
SELECT * FROM app_jobs WHERE app = ? AND status = 'done' AND reason = '' ORDER BY finished_at DESC, id DESC LIMIT 1;

-- name: AppFaceName :exec
UPDATE app_faces SET label = sqlc.arg(label) WHERE package = sqlc.arg(package) AND label = '';
