-- name: DoorSessionCreate :exec
INSERT INTO door_sessions (hash, app, owner_session, member_session, created_at, used_at)
VALUES (sqlc.arg(hash), sqlc.arg(app), sqlc.arg(owner_session), sqlc.arg(member_session), sqlc.arg(now), sqlc.arg(now));

-- name: DoorSessionGet :one
SELECT * FROM door_sessions WHERE hash = sqlc.arg(hash) AND app = sqlc.arg(app) AND created_at > sqlc.arg(since);

-- name: DoorSessionUsed :execrows
UPDATE door_sessions SET used_at = sqlc.arg(now) WHERE hash = sqlc.arg(hash);

-- name: DoorSessionDelete :execrows
DELETE FROM door_sessions WHERE hash = ?;

-- name: DoorSessionsPrune :execrows
DELETE FROM door_sessions WHERE created_at <= ?;

-- name: DoorSessionsKeep :execrows
DELETE FROM door_sessions WHERE (door_sessions.owner_session = sqlc.arg(session) OR door_sessions.member_session = sqlc.arg(session)) AND door_sessions.hash NOT IN (
  SELECT d.hash FROM door_sessions d WHERE d.owner_session = sqlc.arg(session) OR d.member_session = sqlc.arg(session)
  ORDER BY d.used_at DESC, d.rowid DESC LIMIT sqlc.arg(most)
);

-- name: DoorOwnerMay :one
SELECT EXISTS (SELECT 1 FROM sessions s JOIN server_apps a ON a.id = sqlc.arg(app) WHERE s.token_hash = sqlc.arg(session) AND s.expires_at > sqlc.arg(now)) AS may;

-- name: DoorMemberMay :one
SELECT EXISTS (SELECT 1 FROM people_sessions s JOIN people_apps p ON p.person = s.person WHERE p.app = sqlc.arg(app) AND s.token_hash = sqlc.arg(session) AND s.expires_at > sqlc.arg(now)) AS may;

-- name: DoorSessionsMove :execrows
UPDATE door_sessions SET owner_session = sqlc.arg(next) WHERE owner_session = sqlc.arg(session);

-- name: DoorCookieAdd :execrows
INSERT INTO door_cookies (app, name)
SELECT sqlc.arg(app), sqlc.arg(name) WHERE (SELECT count(*) FROM door_cookies c WHERE c.app = sqlc.arg(app)) < CAST(sqlc.arg(most) AS INTEGER)
ON CONFLICT DO NOTHING;

-- name: DoorCookies :many
SELECT name FROM door_cookies WHERE app = ? ORDER BY name;

-- name: DoorPathAdd :execrows
INSERT INTO door_paths (app, name, path)
SELECT sqlc.arg(app), sqlc.arg(name), sqlc.arg(path) WHERE (SELECT count(*) FROM door_paths p WHERE p.app = sqlc.arg(app)) < CAST(sqlc.arg(most) AS INTEGER)
ON CONFLICT DO NOTHING;

-- name: DoorPaths :many
SELECT name, path FROM door_paths WHERE app = ? ORDER BY name, path;

-- name: DoorKey :one
INSERT INTO door_key (id, key) VALUES (1, sqlc.arg(fresh))
ON CONFLICT (id) DO UPDATE SET key = key
RETURNING key;
