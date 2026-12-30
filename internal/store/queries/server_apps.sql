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

-- name: ServerAppUpdatesAlone :execrows
UPDATE server_apps SET updates_alone = ? WHERE id = ?;

-- name: ServerAppPortSet :execrows
UPDATE server_apps SET port = sqlc.arg(port) WHERE id = sqlc.arg(id) AND port = 0;

-- name: ServerAppCardSeen :execrows
UPDATE server_apps SET card_seen_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND card_seen_at = 0;

-- name: ServerAppCardRefusedSet :execrows
UPDATE server_apps SET card_refused_at = ? WHERE id = ?;

-- name: ServerAppEnterAlwaysSet :execrows
UPDATE server_apps SET enter_always = ? WHERE id = ?;

-- name: ServerAppOwnedSet :execrows
UPDATE server_apps SET owned_at = ? WHERE id = ?;

-- name: ServerAppKnownChangedSet :execrows
UPDATE server_apps SET known_changed_at = ? WHERE id = ?;

-- name: ServerAppKnownBack :execrows
UPDATE server_apps SET known_changed_at = 0, owned_at = 0 WHERE id = sqlc.arg(id) AND known_changed_at > 0 AND known_changed_at >= sqlc.arg(made);

-- name: ServerAppOwnerLoginSet :execrows
UPDATE server_apps SET owner_login = ? WHERE id = ?;

-- name: ServerAppInnerHostSet :execrows
UPDATE server_apps SET inner_host = ? WHERE id = ?;

-- name: ServerAppAddressSet :execrows
UPDATE server_apps SET address = ? WHERE id = ?;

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

-- name: ServerAppMachineSet :execrows
UPDATE server_apps SET machine = ? WHERE id = ?;

-- name: ServerAppPlanPut :exec
INSERT INTO server_app_plans (app, hash, plan, tree, pack_version, created_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (app, hash) DO UPDATE SET plan = excluded.plan, tree = excluded.tree, pack_version = excluded.pack_version, created_at = excluded.created_at;

-- name: ServerAppPackVersionAt :one
SELECT pack_version FROM server_app_plans WHERE app = ? AND tree = ? AND pack_version > 0 ORDER BY created_at DESC LIMIT 1;

-- name: ServerAppBase :one
SELECT compose FROM server_app_bases WHERE app = ? AND is_now = 1;

-- name: ServerAppBaseAt :one
SELECT compose FROM server_app_bases WHERE app = ? AND version = ?;

-- name: ServerAppBasePut :exec
INSERT INTO server_app_bases (app, version, compose, is_now) VALUES (?, ?, ?, 0) ON CONFLICT (app, version) DO NOTHING;

-- name: ServerAppBaseNow :exec
UPDATE server_app_bases SET is_now = (version = sqlc.arg(version)) WHERE app = sqlc.arg(app);

-- name: ServerAppBasesForget :exec
DELETE FROM server_app_bases WHERE app = ?;

-- name: ServerAppPlanGet :one
SELECT * FROM server_app_plans WHERE app = ? AND hash = ?;

-- name: ServerAppPlansOf :many
SELECT p.plan FROM server_app_plans p JOIN server_apps a ON a.id = p.app WHERE a.machine = ?;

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
AND hash != (SELECT plan FROM server_apps a WHERE a.id = server_app_plans.app)
AND hash NOT IN (SELECT plan FROM ways_back w WHERE w.thing = 'app:' || server_app_plans.app)
AND NOT EXISTS (SELECT 1 FROM backup_items b WHERE b.thing = 'app:' || server_app_plans.app AND b.label = server_app_plans.hash);

-- name: ServerAppsAsked :many
SELECT DISTINCT app FROM server_app_plans WHERE asked_at > 0 AND approved_at = 0 ORDER BY app;

-- name: ServerAppsBring :execrows
UPDATE server_apps SET machine = '', wanted = 0, state = 'stopped', code = '', since = sqlc.arg(now)
WHERE machine = sqlc.arg(machine) AND machine != '' AND state NOT IN ('draft', 'removed');

-- name: ServerAppPlanPrune :execrows
DELETE FROM server_app_plans WHERE app = sqlc.arg(app) AND server_app_plans.created_at < sqlc.arg(before)
AND hash != (SELECT plan FROM server_apps a WHERE a.id = server_app_plans.app)
AND hash NOT IN (SELECT plan FROM ways_back w WHERE w.thing = 'app:' || server_app_plans.app)
AND NOT EXISTS (SELECT 1 FROM backup_items b WHERE b.thing = 'app:' || server_app_plans.app AND b.label = server_app_plans.hash);

-- name: ServerAppSecretPut :exec
INSERT INTO server_app_secrets (app, name, secret) VALUES (?, ?, ?)
ON CONFLICT (app, name) DO UPDATE SET secret = excluded.secret;

-- name: ServerAppSecrets :many
SELECT * FROM server_app_secrets WHERE app = ? ORDER BY name;

-- name: ServerAppSecretDelete :execrows
DELETE FROM server_app_secrets WHERE app = ? AND name = ?;

-- name: ServerAppPlacementRaise :exec
INSERT INTO server_app_names (app, placement) VALUES (sqlc.arg(app), sqlc.arg(placement))
ON CONFLICT (app) DO UPDATE SET placement = max(placement, excluded.placement);

-- name: ServerAppSetupPut :exec
INSERT INTO server_app_setups (app, kind, chat, own, alone, wished, began_at) VALUES (sqlc.arg(app), sqlc.arg(kind), sqlc.arg(chat), sqlc.arg(own), sqlc.arg(alone), sqlc.arg(wished), sqlc.arg(now))
ON CONFLICT (app) DO UPDATE SET kind = excluded.kind, chat = excluded.chat, own = excluded.own, alone = excluded.alone, wished = excluded.wished, began_at = excluded.began_at,
  told_job = '', rounds = 0, refused = 0, step = '', handed = '', pages = 0, ended_at = 0;

-- name: ServerAppSetupGet :one
SELECT * FROM server_app_setups WHERE app = ?;

-- name: ServerAppSetupsOpen :many
SELECT * FROM server_app_setups WHERE ended_at = 0 ORDER BY began_at, app;

-- name: ServerAppSetupTold :execrows
UPDATE server_app_setups SET told_job = sqlc.arg(job), rounds = rounds + 1 WHERE app = sqlc.arg(app) AND told_job != sqlc.arg(job) AND ended_at = 0;

-- name: ServerAppSetupHeard :execrows
UPDATE server_app_setups SET rounds = 0 WHERE app = ?;

-- name: ServerAppSetupRefused :execrows
UPDATE server_app_setups SET refused = sqlc.arg(refused) WHERE app = sqlc.arg(app);

-- name: ServerAppSetupAgain :execrows
UPDATE server_app_setups SET kind = sqlc.arg(kind), chat = sqlc.arg(chat), told_job = '', rounds = 0, refused = 0, own = 0, wished = 1, step = '', handed = '', ended_at = 0
WHERE app = sqlc.arg(app) AND ended_at > 0;

-- name: ServerAppSetupRest :execrows
UPDATE server_app_setups SET ended_at = sqlc.arg(now) WHERE app = sqlc.arg(app) AND chat = sqlc.arg(chat) AND ended_at = 0;

-- name: ServerAppSetupEnd :execrows
UPDATE server_app_setups SET report = sqlc.arg(report), guide = sqlc.arg(guide), ended_at = sqlc.arg(now) WHERE app = sqlc.arg(app) AND chat = sqlc.arg(chat);

-- name: ServerAppSetupReport :execrows
UPDATE server_app_setups SET report = sqlc.arg(report), guide = sqlc.arg(guide) WHERE app = sqlc.arg(app) AND chat = sqlc.arg(chat);

-- name: ServerAppSetupStep :execrows
UPDATE server_app_setups SET step = sqlc.arg(step), handed = sqlc.arg(handed) WHERE app = sqlc.arg(app) AND ended_at = 0;

-- name: ServerAppSetupWished :execrows
UPDATE server_app_setups SET wished = 1, rounds = 0 WHERE app = ? AND ended_at = 0;

-- name: ServerAppSetupPage :execrows
UPDATE server_app_setups SET pages = pages + 1 WHERE app = sqlc.arg(app) AND pages < sqlc.arg(most);

-- name: ServerAppSetupDelete :execrows
DELETE FROM server_app_setups WHERE app = ?;

-- name: ServerAppRecipePut :exec
INSERT INTO server_app_recipes (app, recipe, page, frame, by, worked_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (app) DO UPDATE SET recipe = excluded.recipe, page = excluded.page, frame = excluded.frame, by = excluded.by, worked_at = excluded.worked_at;

-- name: ServerAppRecipeGet :one
SELECT * FROM server_app_recipes WHERE app = ?;

-- name: ServerAppRecipeDelete :execrows
DELETE FROM server_app_recipes WHERE app = ?;
-- name: ServerAppPlanTrees :many
SELECT hash, tree, approved_at FROM server_app_plans WHERE app = ? ORDER BY created_at, rowid;
