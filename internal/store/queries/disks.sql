-- name: Disks :many
SELECT * FROM disks ORDER BY machine, added_at, id;

-- name: DiskGet :one
SELECT * FROM disks WHERE id = ?;

-- name: DiskPut :exec
INSERT INTO disks (id, machine, name, used_for, comes, drives, state, state_at, seen_at, added_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET machine = excluded.machine, name = excluded.name, used_for = excluded.used_for, comes = excluded.comes,
  drives = excluded.drives, state = excluded.state, state_at = excluded.state_at, seen_at = excluded.seen_at, told = '{}';

-- name: DiskSet :execrows
UPDATE disks SET name = ?, used_for = ?, comes = ? WHERE id = ?;

-- name: DiskSeen :execrows
UPDATE disks SET drives = sqlc.arg(drives), seen_at = sqlc.arg(seen_at),
  state_at = CASE WHEN state = sqlc.arg(state) THEN state_at ELSE sqlc.arg(state_at) END, state = sqlc.arg(state)
WHERE id = sqlc.arg(id);

-- name: DiskTold :execrows
UPDATE disks SET told = ? WHERE id = ?;

-- name: DiskDelete :execrows
DELETE FROM disks WHERE id = ?;

-- name: DisksTurnAway :exec
UPDATE disks SET machine = '-' WHERE machine = '';

-- name: DisksTurnHere :exec
UPDATE disks SET machine = '' WHERE machine = ?;

-- name: DisksTurnThere :exec
UPDATE disks SET machine = ? WHERE machine = '-';

-- name: DiskOrdersTurn :exec
UPDATE disk_orders SET machine = CASE WHEN machine = '' THEN CAST(sqlc.arg(was) AS TEXT) ELSE '' END
WHERE machine = CAST(sqlc.arg(now) AS TEXT) OR machine = '';

-- name: DiskOrderPut :exec
INSERT INTO disk_orders (number, machine, word, disk, drive, name, used_for, actor, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DiskOrderEnd :execrows
UPDATE disk_orders SET code = sqlc.arg(code), ended_at = sqlc.arg(ended_at), disk = CASE WHEN disk = '' THEN sqlc.arg(disk) ELSE disk END
WHERE number = sqlc.arg(number) AND ended_at = 0;

-- name: DiskOrdersOpen :many
SELECT * FROM disk_orders WHERE ended_at = 0 ORDER BY number;

-- name: DiskOrderLast :one
SELECT * FROM disk_orders WHERE machine = ? ORDER BY number DESC LIMIT 1;

-- name: DiskOrders :many
SELECT * FROM disk_orders ORDER BY number DESC LIMIT ?;

-- name: DiskOrdersOf :many
SELECT * FROM disk_orders WHERE disk = ? ORDER BY number DESC LIMIT ?;

-- name: DiskHealthGet :one
SELECT * FROM disk_health WHERE drive = ?;

-- name: DiskHealthPut :exec
INSERT INTO disk_health (drive, first, week, week_at, last, last_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (drive) DO UPDATE SET week = excluded.week, week_at = excluded.week_at, last = excluded.last, last_at = excluded.last_at;
