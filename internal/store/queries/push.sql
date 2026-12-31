-- name: PushKeyGet :one
SELECT secret, public_key FROM push_key WHERE id = 1;

-- name: PushKeyPut :exec
INSERT INTO push_key (id, secret, public_key) VALUES (1, ?, ?);

-- name: PushKeyDrop :exec
DELETE FROM push_key;

-- name: PushDevices :many
SELECT * FROM push_devices ORDER BY created_at, id;

-- name: PushDevice :one
SELECT * FROM push_devices WHERE id = ?;

-- name: PushDeviceAt :one
SELECT * FROM push_devices WHERE endpoint = ?;

-- name: PushDeviceCount :one
SELECT COUNT(*) FROM push_devices;

-- name: PushDevicePut :exec
INSERT INTO push_devices (id, endpoint, public_key, secret, user_agent, words, session, session_ends, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: PushDeviceRenew :execrows
UPDATE push_devices SET endpoint = sqlc.arg(endpoint), public_key = sqlc.arg(public_key), secret = sqlc.arg(secret), user_agent = sqlc.arg(user_agent), session = sqlc.arg(session), session_ends = sqlc.arg(session_ends)
WHERE id = sqlc.arg(id);

-- name: PushDeviceWords :execrows
UPDATE push_devices SET words = ? WHERE id = ?;

-- name: PushDeviceState :exec
UPDATE push_devices SET trouble = sqlc.arg(trouble), last_at = CASE WHEN sqlc.arg(trouble) = '' THEN CAST(sqlc.arg(now) AS INTEGER) ELSE last_at END WHERE id = sqlc.arg(id);

-- name: PushDeviceDelete :execrows
DELETE FROM push_devices WHERE id = ?;

-- name: PushDevicesDrop :exec
DELETE FROM push_devices;

-- name: PushDevicesSignedOut :execrows
DELETE FROM push_devices WHERE session_ends > sqlc.arg(now) AND NOT EXISTS (SELECT 1 FROM sessions s WHERE s.token_hash = push_devices.session);

-- name: PushDevicesExtended :exec
UPDATE push_devices SET session_ends = (SELECT s.expires_at FROM sessions s WHERE s.token_hash = push_devices.session)
WHERE EXISTS (SELECT 1 FROM sessions s WHERE s.token_hash = push_devices.session AND s.expires_at > push_devices.session_ends);

-- name: PushFresh :many
SELECT id, push, created_at FROM inbox_items WHERE push != '' AND pushed = 0 ORDER BY created_at, id LIMIT 200;

-- name: PushTaken :exec
UPDATE inbox_items SET pushed = 1 WHERE id = ? AND created_at = ?;

-- name: PushTakenAll :exec
UPDATE inbox_items SET pushed = 1 WHERE push != '' AND pushed = 0;

-- name: PushNotePut :exec
INSERT INTO push_notes (device, tag, item, state, next_at, until) VALUES (?, ?, ?, 'wait', ?, ?)
ON CONFLICT (device, tag) DO UPDATE SET item = excluded.item, state = 'wait', turn = turn + 1, tries = 0, next_at = excluded.next_at, until = excluded.until;

-- name: PushDevicesDue :many
SELECT DISTINCT device FROM push_notes WHERE state != 'shown' AND next_at <= sqlc.arg(now);

-- name: PushNoteDue :one
SELECT sqlc.embed(n), sqlc.embed(d) FROM push_notes n JOIN push_devices d ON d.id = n.device
WHERE n.device = sqlc.arg(device) AND n.state != 'shown' AND n.next_at <= sqlc.arg(now)
ORDER BY n.state = 'wait' AND substr(n.item, 1, 5) = 'ring:' DESC, n.next_at, n.tag LIMIT 1;

-- name: PushNoteTried :execrows
UPDATE push_notes SET tries = tries + 1 WHERE device = ? AND tag = ? AND turn = ?;

-- name: PushNoteNext :one
SELECT CAST(COALESCE(MIN(next_at), 0) AS INTEGER) FROM push_notes WHERE state != 'shown';

-- name: PushNoteCount :one
SELECT COUNT(*) FROM push_notes;

-- name: PushNoteShown :exec
UPDATE push_notes SET state = 'shown', turn = turn + 1, tries = 0 WHERE device = ? AND tag = ? AND turn = ?;

-- name: PushNoteLater :exec
UPDATE push_notes SET next_at = ? WHERE device = ? AND tag = ? AND turn = ?;

-- name: PushNoteDrop :exec
DELETE FROM push_notes WHERE device = ? AND tag = ? AND turn = ?;

-- name: PushNoteUnsent :exec
DELETE FROM push_notes WHERE item = ? AND state = 'wait' AND tries = 0;

-- name: PushNoteOver :exec
UPDATE push_notes SET state = 'over', turn = turn + 1, tries = 0, next_at = sqlc.arg(at), until = MAX(until, sqlc.arg(at) + 3600) WHERE item = sqlc.arg(item) AND state != 'over';

-- name: PushRingsOver :exec
UPDATE push_notes SET state = 'over', turn = turn + 1, tries = 0, next_at = sqlc.arg(at), until = MAX(until, sqlc.arg(at) + 3600) WHERE substr(item, 1, 5) = 'ring:' AND state != 'over';

-- name: PushNotesUnsent :exec
DELETE FROM push_notes WHERE state = 'wait' AND tries = 0 AND substr(item, 1, 4) = 'inb_' AND NOT EXISTS (
  SELECT 1 FROM inbox_items i WHERE i.id = push_notes.item AND i.done_at = 0 AND i.stale_at = 0 AND (i.status = 'pending' OR (i.status = 'open' AND i.read_at = 0)));

-- name: PushNotesSettled :exec
UPDATE push_notes SET state = 'over', turn = turn + 1, tries = 0, next_at = sqlc.arg(now), until = MAX(until, sqlc.arg(now) + 3600) WHERE state != 'over' AND substr(item, 1, 4) = 'inb_' AND NOT EXISTS (
  SELECT 1 FROM inbox_items i WHERE i.id = push_notes.item AND i.done_at = 0 AND i.stale_at = 0 AND (i.status = 'pending' OR (i.status = 'open' AND i.read_at = 0)));

-- name: PushNotesSettledHere :exec
DELETE FROM push_notes WHERE device IN (SELECT d.id FROM push_devices d WHERE d.session = sqlc.arg(session)) AND substr(item, 1, 4) = 'inb_' AND NOT EXISTS (
  SELECT 1 FROM inbox_items i WHERE i.id = push_notes.item AND i.done_at = 0 AND i.stale_at = 0 AND (i.status = 'pending' OR (i.status = 'open' AND i.read_at = 0)));

-- name: PushNotesOld :exec
DELETE FROM push_notes WHERE (state != 'shown' AND until <= sqlc.arg(now)) OR (state = 'shown' AND until <= sqlc.arg(old));
