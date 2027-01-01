-- name: ServerAppAwayPut :exec
INSERT INTO server_apps_away (id, app, title, machine, plan, was, code, copy, copied_at, proved, size, put_at, days, until, way, job, kept)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ServerAppAwayGet :one
SELECT * FROM server_apps_away WHERE id = ?;

-- name: ServerAppsAway :many
SELECT * FROM server_apps_away ORDER BY put_at DESC, id;

-- name: ServerAppAwayOfCopy :one
SELECT id FROM server_apps_away WHERE copy = ? AND way != 'back';

-- name: ServerAppAwayKeep :execrows
UPDATE server_apps_away SET days = sqlc.arg(days), until = sqlc.arg(until), told_at = 0 WHERE id = sqlc.arg(id);

-- name: ServerAppAwayTold :execrows
UPDATE server_apps_away SET told_at = sqlc.arg(now), until = sqlc.arg(until) WHERE id = sqlc.arg(id) AND told_at = 0;

-- name: ServerAppAwayWay :execrows
UPDATE server_apps_away SET way = sqlc.arg(way), job = sqlc.arg(job) WHERE id = sqlc.arg(id);

-- name: ServerAppAwayOver :execrows
UPDATE server_apps_away SET way = '', job = '' WHERE job = sqlc.arg(job) AND way != '';

-- name: ServerAppAwayDelete :execrows
DELETE FROM server_apps_away WHERE id = ?;

-- name: ServerAppsAwayTurn :exec
UPDATE server_apps_away SET machine = CASE WHEN machine = '' THEN CAST(sqlc.arg(was) AS TEXT) ELSE '' END
WHERE machine = CAST(sqlc.arg(now) AS TEXT) OR machine = '';

-- name: ServerAppAwaySecretPut :exec
INSERT INTO server_app_away_secrets (away, person, name, secret) VALUES (?, ?, ?, ?)
ON CONFLICT (away, person, name) DO UPDATE SET secret = excluded.secret;

-- name: ServerAppAwaySecrets :many
SELECT * FROM server_app_away_secrets WHERE away = ? ORDER BY person, name;

-- name: ServerAppAwaySecretDelete :execrows
DELETE FROM server_app_away_secrets WHERE away = ? AND person = ? AND name = ?;

-- name: ServerAppAwaySecretsClear :exec
DELETE FROM server_app_away_secrets WHERE away = ?;

-- name: ServerAppSecretsClear :exec
DELETE FROM server_app_secrets WHERE app = ?;

-- name: PersonLoginsClear :exec
DELETE FROM people_logins WHERE app = ?;

-- name: PersonsOfApp :many
SELECT person FROM people_apps WHERE app = ? ORDER BY person;

-- name: ServerAppPutBack :exec
INSERT INTO server_apps (id, title, machine, placement, plan, wanted, state, code, since, created_at, updates_alone, port, card_seen_at, inner_host, address, card_refused_at, enter_always, owned_at, owner_login, known_changed_at, steps_seen_at, seat)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ServerAppPlanPutBack :exec
INSERT INTO server_app_plans (app, hash, plan, tree, approved_at, approved_by, asked_at, asked_by, created_at, pack_version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ServerAppSetupPutBack :exec
INSERT OR REPLACE INTO server_app_setups (app, kind, chat, told_job, rounds, refused, began_at, ended_at, report, guide, own, wished, step, handed, pages, alone)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ServerAppPlansAll :many
SELECT * FROM server_app_plans WHERE app = ? ORDER BY created_at, rowid;
