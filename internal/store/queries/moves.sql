-- name: WayBackPut :exec
INSERT INTO ways_back (job, thing, kind, machine, placement, plan, copy, left_at, delete_at, seat) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (job) DO NOTHING;

-- name: WayBackNewest :one
SELECT * FROM ways_back WHERE thing = ? AND delete_at > sqlc.arg(now) ORDER BY left_at DESC, rowid DESC LIMIT 1;

-- name: WaysBackOf :many
SELECT * FROM ways_back WHERE thing = ? ORDER BY left_at DESC, rowid DESC;

-- name: WaysBackAt :many
SELECT * FROM ways_back WHERE machine = ? AND kind = 'move' ORDER BY thing, placement;

-- name: WaysBackDue :many
SELECT * FROM ways_back WHERE delete_at <= sqlc.arg(now) ORDER BY delete_at, job;

-- name: WayBackDelete :execrows
DELETE FROM ways_back WHERE job = ?;

-- name: WaysBackEnd :execrows
UPDATE ways_back SET delete_at = 0 WHERE thing = ?;

-- name: WayBackKeep :execrows
UPDATE ways_back SET delete_at = ? WHERE job = ? AND delete_at > 0;

-- name: WaysBackLost :execrows
DELETE FROM ways_back WHERE machine = ?;

-- name: ServerAppMove :execrows
UPDATE server_apps SET machine = sqlc.arg(machine), seat = sqlc.arg(seat), placement = sqlc.arg(placement)
WHERE id = sqlc.arg(id) AND placement = sqlc.arg(was) AND sqlc.arg(placement) > placement;

-- name: PhonePlacementNext :one
UPDATE devices SET placed_last = max(placed_last, placement) + 1 WHERE id = ? RETURNING placed_last;

-- name: PhoneMove :execrows
UPDATE devices SET machine = sqlc.arg(machine), placement = sqlc.arg(placement)
WHERE id = sqlc.arg(id) AND placement = sqlc.arg(was) AND sqlc.arg(placement) > placement;

-- name: ServerAppVersionPut :exec
INSERT INTO server_app_versions (app, service, tag, digest, notes, code, looked_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (app, service) DO UPDATE SET tag = excluded.tag, digest = excluded.digest, notes = excluded.notes, code = excluded.code, looked_at = excluded.looked_at;

-- name: ServerAppVersions :many
SELECT * FROM server_app_versions WHERE app = ? ORDER BY service;

-- name: ServerAppVersionsAll :many
SELECT * FROM server_app_versions ORDER BY app, service;

-- name: ServerAppVersionsForget :execrows
DELETE FROM server_app_versions WHERE app = ?;

-- name: PhonePlacementRaise :exec
UPDATE devices SET placed_last = max(placed_last, sqlc.arg(placement)) WHERE id = sqlc.arg(id);
