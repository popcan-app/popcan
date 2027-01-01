-- name: PersonCreate :exec
INSERT INTO people (id, name, email, webauthn_id, created_at) VALUES (?, ?, ?, ?, ?);

-- name: PersonGet :one
SELECT * FROM people WHERE id = ?;

-- name: PersonByHandle :one
SELECT * FROM people WHERE webauthn_id = ?;

-- name: PersonList :many
SELECT * FROM people ORDER BY name COLLATE NOCASE, id;

-- name: PersonUpdate :execrows
UPDATE people SET name = ?, email = ? WHERE id = ?;

-- name: PersonSeen :exec
UPDATE people SET seen_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND seen_at < sqlc.arg(now);

-- name: PersonDelete :execrows
DELETE FROM people WHERE id = ?;

-- name: PersonPasskeyCreate :exec
INSERT INTO people_passkeys (id, person, name, credential, created_at) VALUES (?, ?, ?, ?, ?);

-- name: PersonPasskeys :many
SELECT * FROM people_passkeys WHERE person = ? ORDER BY created_at, id;

-- name: PersonPasskeysAll :many
SELECT person, COUNT(*) AS passkeys, CAST(MIN(created_at) AS INTEGER) AS since FROM people_passkeys GROUP BY person ORDER BY person;

-- name: PersonPasskeyUsed :execrows
UPDATE people_passkeys SET credential = ?, last_used_at = ? WHERE id = ? AND person = ?;

-- name: PersonPasskeyRename :execrows
UPDATE people_passkeys SET name = ? WHERE id = ? AND person = ?;

-- name: PersonPasskeyDelete :execrows
DELETE FROM people_passkeys WHERE id = ? AND person = ?;

-- name: PersonPasskeysDelete :execrows
DELETE FROM people_passkeys WHERE person = ?;

-- name: PersonInvitePut :exec
INSERT INTO people_invites (hash, person, expires_at) VALUES (?, ?, ?)
ON CONFLICT (person) DO UPDATE SET hash = excluded.hash, expires_at = excluded.expires_at, used_at = 0;

-- name: PersonInviteGet :one
SELECT * FROM people_invites WHERE hash = ?;

-- name: PersonInviteTake :one
UPDATE people_invites SET used_at = sqlc.arg(now) WHERE hash = sqlc.arg(hash) AND used_at = 0 AND expires_at > sqlc.arg(now) RETURNING person;

-- name: PersonInviteDelete :exec
DELETE FROM people_invites WHERE person = ?;

-- name: PersonInvites :many
SELECT * FROM people_invites WHERE used_at = 0 AND expires_at > ? ORDER BY person;

-- name: PersonAppPut :exec
INSERT INTO people_apps (person, app) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: PersonAppsClear :exec
DELETE FROM people_apps WHERE person = ?;

-- name: PersonApps :many
SELECT a.* FROM server_apps a JOIN people_apps p ON p.app = a.id WHERE p.person = ? ORDER BY a.title COLLATE NOCASE, a.id;

-- name: PersonAppsAll :many
SELECT person, app FROM people_apps ORDER BY person, app;

-- name: PersonLoginPut :exec
INSERT INTO people_logins (person, app, login, secret) VALUES (?, ?, ?, ?)
ON CONFLICT (person, app) DO UPDATE SET login = excluded.login, secret = excluded.secret,
  good_at = CASE WHEN login = excluded.login AND good_at > 0 THEN good_at ELSE 0 END;

-- name: PersonLoginGet :one
SELECT * FROM people_logins WHERE person = ? AND app = ?;

-- name: PersonLogins :many
SELECT * FROM people_logins WHERE person = ? ORDER BY app;

-- name: PersonLoginsOfApp :many
SELECT * FROM people_logins WHERE app = ? ORDER BY person;

-- name: PersonLoginsAll :many
SELECT person, app, good_at FROM people_logins ORDER BY person, app;

-- name: PersonLoginDelete :execrows
DELETE FROM people_logins WHERE person = ? AND app = ?;

-- name: PersonSessionCreate :exec
INSERT INTO people_sessions (token_hash, person, created_at, expires_at, used_at, user_agent)
VALUES (sqlc.arg(token_hash), sqlc.arg(person), sqlc.arg(now), sqlc.arg(expires_at), sqlc.arg(now), sqlc.arg(user_agent));

-- name: PersonSessionGet :one
SELECT * FROM people_sessions WHERE token_hash = sqlc.arg(token_hash) AND expires_at > sqlc.arg(now);

-- name: PersonSessions :many
SELECT * FROM people_sessions WHERE person = sqlc.arg(person) AND expires_at > sqlc.arg(now) ORDER BY used_at DESC, created_at DESC, token_hash;

-- name: PersonSessionUsed :exec
UPDATE people_sessions SET used_at = sqlc.arg(now) WHERE token_hash = sqlc.arg(token_hash) AND used_at < sqlc.arg(now);

-- name: PersonSessionDelete :execrows
DELETE FROM people_sessions WHERE token_hash = ?;

-- name: PersonSessionsDelete :execrows
DELETE FROM people_sessions WHERE person = ?;

-- name: PersonSessionsDeleteOthers :execrows
DELETE FROM people_sessions WHERE person = sqlc.arg(person) AND token_hash != sqlc.arg(token_hash);

-- name: PersonSessionsPrune :execrows
DELETE FROM people_sessions WHERE expires_at <= ?;
