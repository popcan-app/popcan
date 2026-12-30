-- name: HoleAnswers :many
SELECT * FROM holes_answers ORDER BY ecosystem, name, version;

-- name: PutHoleAnswer :exec
INSERT INTO holes_answers (ecosystem, name, version, found, asked_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(ecosystem, name, version) DO UPDATE SET found = excluded.found, asked_at = excluded.asked_at;

-- name: DropHoleAnswer :exec
DELETE FROM holes_answers WHERE ecosystem = ? AND name = ? AND version = ?;

-- name: HolesKnown :many
SELECT * FROM holes_known ORDER BY id;

-- name: PutHoleKnown :exec
INSERT INTO holes_known (id, modified, doc) VALUES (?, ?, ?)
ON CONFLICT(id) DO UPDATE SET modified = excluded.modified, doc = excluded.doc;

-- name: DropHoleKnown :exec
DELETE FROM holes_known WHERE id = ?;

-- name: HoleThings :many
SELECT * FROM holes_things ORDER BY kind, id;

-- name: PutHoleThing :exec
INSERT INTO holes_things (kind, id, told, away, chat, given_at, noticed_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(kind, id) DO UPDATE SET told = excluded.told, away = excluded.away, chat = excluded.chat, given_at = excluded.given_at, noticed_at = excluded.noticed_at;

-- name: DropHoleThing :exec
DELETE FROM holes_things WHERE kind = ? AND id = ?;

-- name: HolesState :one
SELECT * FROM holes_state WHERE id = 1;

-- name: SetHolesTried :exec
UPDATE holes_state SET tried_at = ?, problem = ? WHERE id = 1;

-- name: SetHolesChecked :exec
UPDATE holes_state SET checked_at = ?, tried_at = ?, problem = '' WHERE id = 1;

-- name: SetHolesAttacked :exec
UPDATE holes_state SET attacked = ?, attacks_at = ? WHERE id = 1;

-- name: PagePackages :many
SELECT p.name, p.title, p.packages, CAST(COALESCE(s.packages, '[]') AS TEXT) AS published, CAST(s.name IS NOT NULL AS INTEGER) AS online
FROM public_pages p LEFT JOIN published_pages s ON s.name = p.name ORDER BY p.name;
