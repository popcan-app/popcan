-- name: ServerAppCreate :exec
INSERT INTO server_apps (id, title, machine, placement, state, since, created_at)
VALUES (sqlc.arg(id), sqlc.arg(title), sqlc.arg(machine), sqlc.arg(placement), sqlc.arg(state), sqlc.arg(now), sqlc.arg(now));

-- name: ServerAppGet :one
SELECT * FROM server_apps WHERE id = ?;

-- name: ServerAppList :many
SELECT * FROM server_apps ORDER BY title COLLATE NOCASE, id;

-- name: ServerAppStateSet :execrows
UPDATE server_apps SET since = CASE WHEN state = sqlc.arg(state) THEN since ELSE sqlc.arg(now) END, state = sqlc.arg(state), code = sqlc.arg(code) WHERE id = sqlc.arg(id);

-- name: ServerAppWantedSet :execrows
UPDATE server_apps SET wanted = ? WHERE id = ?;

-- name: ServerAppPlanSwitch :execrows
UPDATE server_apps SET plan = sqlc.arg(plan), title = sqlc.arg(title)
WHERE id = sqlc.arg(id) AND EXISTS (SELECT 1 FROM server_app_plans p WHERE p.app = server_apps.id AND p.hash = sqlc.arg(plan) AND p.approved_at > 0);

-- name: ServerAppDelete :execrows
DELETE FROM server_apps WHERE id = ?;

-- name: ServerAppPlacementNext :one
INSERT INTO server_app_names (app, placement) VALUES (?, 1)
ON CONFLICT (app) DO UPDATE SET placement = placement + 1
RETURNING placement;

-- name: ServerAppPlacementSet :execrows
UPDATE server_apps SET placement = ? WHERE id = ?;

-- name: ServerAppPlanPut :exec
INSERT INTO server_app_plans (app, hash, plan, tree, created_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (app, hash) DO UPDATE SET tree = excluded.tree, created_at = excluded.created_at;

-- name: ServerAppPlanGet :one
SELECT * FROM server_app_plans WHERE app = ? AND hash = ?;

-- name: ServerAppPlanNewest :one
SELECT * FROM server_app_plans WHERE app = ? ORDER BY created_at DESC, rowid DESC LIMIT 1;

-- name: ServerAppPlanApprove :execrows
UPDATE server_app_plans SET approved_at = ?, approved_by = ? WHERE app = ? AND hash = ?;

-- name: ServerAppPlanAsk :execrows
UPDATE server_app_plans SET asked_at = ?, asked_by = ?, approved_at = 0, approved_by = ''
WHERE app = ? AND hash = ? AND hash != (SELECT plan FROM server_apps a WHERE a.id = server_app_plans.app)
AND NOT EXISTS (SELECT 1 FROM server_jobs j WHERE j.thing = 'app:' || server_app_plans.app AND j.status = 'running');

-- name: ServerAppPlanReplaced :execrows
DELETE FROM server_app_plans WHERE app = sqlc.arg(app) AND hash != sqlc.arg(newest) AND approved_at = 0
AND hash != (SELECT plan FROM server_apps a WHERE a.id = server_app_plans.app);

-- name: ServerAppsAsked :many
SELECT DISTINCT app FROM server_app_plans WHERE asked_at > 0 AND approved_at = 0 ORDER BY app;

-- name: ServerAppPlanPrune :execrows
DELETE FROM server_app_plans WHERE app = sqlc.arg(app) AND server_app_plans.created_at < sqlc.arg(before)
AND hash != (SELECT plan FROM server_apps a WHERE a.id = server_app_plans.app);

-- name: ServerAppSecretPut :exec
INSERT INTO server_app_secrets (app, name, secret) VALUES (?, ?, ?)
ON CONFLICT (app, name) DO UPDATE SET secret = excluded.secret;

-- name: ServerAppSecrets :many
SELECT * FROM server_app_secrets WHERE app = ? ORDER BY name;

-- name: ServerAppSecretDelete :execrows
DELETE FROM server_app_secrets WHERE app = ? AND name = ?;

-- name: ServerAppFilesPut :exec
INSERT OR REPLACE INTO server_app_files (app, tree, files) VALUES (?, ?, ?);

-- name: ServerAppFilesGet :one
SELECT files FROM server_app_files WHERE app = ? AND tree = ?;

-- name: ServerAppFilesNewest :one
SELECT files FROM server_app_files WHERE app = ? ORDER BY id DESC LIMIT 1;

-- name: ServerAppFilesPrune :execrows
DELETE FROM server_app_files WHERE server_app_files.app = sqlc.arg(app) AND server_app_files.tree != sqlc.arg(newest)
AND server_app_files.tree NOT IN (SELECT p.tree FROM server_app_plans p WHERE p.app = server_app_files.app);

-- name: ServerAppFilesDelete :exec
DELETE FROM server_app_files WHERE app = ?;
