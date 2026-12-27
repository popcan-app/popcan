-- name: MachineMain :one
SELECT * FROM machine_main WHERE id = 1;

-- name: MachineMainPut :exec
INSERT INTO machine_main (id, way, was, name, since, backup_at, addresses, tell_until, clear_at) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET way = excluded.way, was = excluded.was, name = excluded.name, since = excluded.since, backup_at = excluded.backup_at,
  addresses = excluded.addresses, tell_until = excluded.tell_until, told_at = 0, clear_at = excluded.clear_at;

-- name: MachineMainTold :execrows
UPDATE machine_main SET told_at = ? WHERE id = 1 AND told_at = 0;

-- name: MachineMainClearAt :execrows
UPDATE machine_main SET clear_at = ? WHERE id = 1 AND way = 'move';

-- name: MachineMainForget :exec
DELETE FROM machine_main;

-- name: MachineRekey :execrows
UPDATE machines SET public_key = ?, address = ? WHERE id = ? AND state != 'removed';

-- name: PhoneTurn :exec
UPDATE devices SET machine = CASE WHEN machine = '' THEN CAST(sqlc.arg(was) AS TEXT) ELSE '' END
WHERE machine = CAST(sqlc.arg(now) AS TEXT) OR machine = '' AND data_id != '';

-- name: ServerAppsTurn :exec
UPDATE server_apps SET machine = CASE WHEN machine = '' THEN CAST(sqlc.arg(was) AS TEXT) ELSE '' END
WHERE machine = CAST(sqlc.arg(now) AS TEXT) OR machine = '' AND state != 'draft';

-- name: WaysBackTurn :exec
UPDATE ways_back SET machine = CASE WHEN machine = '' THEN CAST(sqlc.arg(was) AS TEXT) ELSE '' END
WHERE machine = CAST(sqlc.arg(now) AS TEXT) OR machine = '';

-- name: BackupItemsRename :exec
UPDATE backup_items SET thing = sqlc.arg(after) WHERE thing = sqlc.arg(before);

-- name: BackupAreasRename :exec
UPDATE backup_areas SET thing = sqlc.arg(after) WHERE thing = sqlc.arg(before);

-- name: BackupPlansRename :exec
UPDATE backup_plans SET thing = sqlc.arg(after) WHERE thing = sqlc.arg(before);

-- name: ServerJobsRename :exec
UPDATE server_jobs SET thing = sqlc.arg(after) WHERE thing = sqlc.arg(before);

-- name: PhoneFillsDrop :exec
DELETE FROM phone_fills WHERE machine = ?;

-- name: BackupMadeAt :one
SELECT CAST(COALESCE(MAX(created_at), 0) / 1000 AS INTEGER) FROM backup_items WHERE thing = 'popcan';
