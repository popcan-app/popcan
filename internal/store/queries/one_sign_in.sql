-- name: OIDCKeyGet :one
SELECT * FROM oidc_keys WHERE id = 1;

-- name: OIDCKeyPut :execrows
INSERT INTO oidc_keys (id, key, salt, owner, made_at) VALUES (1, ?, ?, ?, ?) ON CONFLICT DO NOTHING;

-- name: PersonNameTake :execrows
INSERT INTO people_names (name) VALUES (?) ON CONFLICT DO NOTHING;

-- name: PersonLastingLoginSet :execrows
UPDATE people SET login = sqlc.arg(login) WHERE id = sqlc.arg(id) AND login = '';

-- name: PersonLoginJoined :execrows
UPDATE people_logins SET good_at = sqlc.arg(now) WHERE person = sqlc.arg(person) AND app = sqlc.arg(app) AND login = sqlc.arg(login);

-- name: PersonLoginMake :execrows
INSERT INTO people_logins (person, app, login, secret, good_at)
SELECT sqlc.arg(person), sqlc.arg(app), sqlc.arg(login), sqlc.arg(secret), -1
WHERE EXISTS (SELECT 1 FROM people_apps WHERE people_apps.person = sqlc.arg(person) AND people_apps.app = sqlc.arg(app))
ON CONFLICT DO NOTHING;

-- name: PersonLoginMade :execrows
UPDATE people_logins SET good_at = sqlc.arg(good_at) WHERE person = sqlc.arg(person) AND app = sqlc.arg(app) AND secret = sqlc.arg(secret) AND good_at < 0;

-- name: PersonLoginsUnmade :execrows
UPDATE people_logins SET good_at = -1 WHERE app = sqlc.arg(app) AND good_at > sqlc.arg(copied);

-- name: PersonLoginsRestored :execrows
UPDATE people_logins SET good_at = 0 WHERE app = sqlc.arg(app) AND good_at > sqlc.arg(copied);

-- name: ServerAppSignInGet :one
SELECT * FROM server_app_sign_ins WHERE app = ?;

-- name: ServerAppSignIns :many
SELECT * FROM server_app_sign_ins ORDER BY app;

-- name: ServerAppSignInPutBack :exec
INSERT INTO server_app_sign_ins (app, state, code, step, begun_at, on_at, address, seen, form, at)
VALUES (sqlc.arg(app), sqlc.arg(state), sqlc.arg(code), sqlc.arg(step), sqlc.arg(begun_at), sqlc.arg(on_at), sqlc.arg(address), sqlc.arg(seen), sqlc.arg(form), sqlc.arg(at));

-- name: ServerAppSignInState :exec
INSERT INTO server_app_sign_ins (app, state, code, step, at) VALUES (sqlc.arg(app), sqlc.arg(state), sqlc.arg(code), sqlc.arg(step), sqlc.arg(now))
ON CONFLICT (app) DO UPDATE SET state = excluded.state, code = excluded.code, step = excluded.step, at = excluded.at;

-- name: ServerAppSignInSeen :exec
INSERT INTO server_app_sign_ins (app, seen, at) VALUES (sqlc.arg(app), sqlc.arg(address), sqlc.arg(now))
ON CONFLICT (app) DO UPDATE SET seen = excluded.seen WHERE seen != excluded.seen;

-- name: ServerAppSignInShut :exec
INSERT INTO server_app_sign_ins (app, begun_at, form, at) VALUES (sqlc.arg(app), sqlc.arg(now), sqlc.arg(form), sqlc.arg(now))
ON CONFLICT (app) DO UPDATE SET open = 0, form = excluded.form, at = excluded.at, begun_at = CASE WHEN begun_at <= 0 THEN excluded.begun_at ELSE begun_at END;

-- name: ServerAppSignInClose :execrows
UPDATE server_app_sign_ins SET open = 0 WHERE app = ?;

-- name: ServerAppSignInOpen :execrows
UPDATE server_app_sign_ins SET state = 'on', code = '', step = '', open = 1, tries = 0, address = sqlc.arg(address), at = sqlc.arg(now),
  on_at = CASE WHEN on_at = 0 THEN sqlc.arg(now) ELSE on_at END
WHERE app = sqlc.arg(app);

-- name: ServerAppSignInDone :execrows
UPDATE server_app_sign_ins SET done = sqlc.arg(done) WHERE app = sqlc.arg(app);

-- name: ServerAppSignInTried :execrows
UPDATE server_app_sign_ins SET tries = tries + 1 WHERE app = ?;

-- name: ServerAppSignInAnew :execrows
UPDATE server_app_sign_ins SET state = '', code = '', step = '', open = 0, begun_at = -1, on_at = 0, done = '', address = '', tries = 0, at = sqlc.arg(now)
WHERE app = sqlc.arg(app);

-- name: ServerAppSignInRestored :execrows
UPDATE server_app_sign_ins SET open = 0, done = '', tries = 0, state = CASE WHEN state = 'own' AND at > sqlc.arg(copied) THEN '' ELSE state END,
  begun_at = CASE WHEN begun_at < 0 OR begun_at > sqlc.arg(copied) THEN 0 ELSE begun_at END,
  on_at = CASE WHEN on_at > sqlc.arg(copied) THEN 0 ELSE on_at END
WHERE app = sqlc.arg(app);

-- name: ServerAppSettingPut :exec
INSERT INTO server_app_settings (app, name, state, at) VALUES (sqlc.arg(app), sqlc.arg(name), sqlc.arg(state), sqlc.arg(now))
ON CONFLICT (app, name) DO UPDATE SET state = excluded.state, at = excluded.at;

-- name: ServerAppSettingsOf :many
SELECT * FROM server_app_settings WHERE app = ? ORDER BY name;

-- name: ServerAppSettingsRestored :execrows
DELETE FROM server_app_settings WHERE app = sqlc.arg(app) AND at > sqlc.arg(copied);
