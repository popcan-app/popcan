-- name: MachineSelf :one
SELECT machine, key_secret FROM machine_self WHERE id = 1;

-- name: MachineSelfPut :exec
INSERT INTO machine_self (id, machine, key_secret) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET machine = excluded.machine, key_secret = excluded.key_secret;

-- name: MachineSelfAddresses :one
SELECT addresses FROM machine_self WHERE id = 1;

-- name: MachineSelfAddressesSet :execrows
UPDATE machine_self SET addresses = sqlc.arg(addresses) WHERE id = 1 AND addresses != sqlc.arg(addresses);

-- name: MachineRows :many
SELECT * FROM machines ORDER BY joined_at, id;

-- name: MachineRowPut :exec
INSERT INTO machines (id, name, public_key, address, state, exit_on, facts, networks, joined_from, joined_at, seen_at, told_at, removed_at, fills_from, fills_stopped_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: MachineSelfClear :exec
DELETE FROM machine_self;

-- name: MachineCodesClear :exec
DELETE FROM machine_codes;

-- name: MachineRowsClear :exec
DELETE FROM machines;

-- name: MachineAdd :exec
INSERT INTO machines (id, name, public_key, address, facts, networks, joined_from, joined_at, seen_at)
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(public_key), sqlc.arg(address), sqlc.arg(facts), sqlc.arg(networks), sqlc.arg(joined_from), sqlc.arg(now), sqlc.arg(now));

-- name: MachineGet :one
SELECT * FROM machines WHERE id = ? AND state != 'removed';

-- name: MachineOfKey :one
SELECT * FROM machines WHERE public_key = ?;

-- name: MachineList :many
SELECT * FROM machines WHERE state != 'removed' ORDER BY joined_at, id LIMIT 100;

-- name: MachineRename :execrows
UPDATE machines SET name = ? WHERE id = ? AND state != 'removed';

-- name: MachineExitSet :execrows
UPDATE machines SET exit_on = ? WHERE id = ? AND state = 'joined';

-- name: MachineSaid :execrows
UPDATE machines SET facts = sqlc.arg(facts), networks = CASE WHEN CAST(sqlc.arg(networks) AS TEXT) = '' THEN networks ELSE CAST(sqlc.arg(networks) AS TEXT) END,
  seen_at = max(seen_at, CAST(sqlc.arg(seen_at) AS INTEGER)) WHERE id = sqlc.arg(id) AND state != 'removed';

-- name: MachineSeen :exec
UPDATE machines SET seen_at = max(seen_at, CAST(sqlc.arg(seen_at) AS INTEGER)) WHERE id = sqlc.arg(id) AND state != 'removed';

-- name: MachineTold :execrows
UPDATE machines SET told_at = sqlc.arg(told_at) WHERE id = sqlc.arg(id) AND state != 'removed' AND (told_at = 0) != (sqlc.arg(told_at) = 0);

-- name: MachineLeave :execrows
UPDATE machines SET state = 'leaving', exit_on = 0 WHERE machines.id = ? AND state != 'removed' AND machines.id NOT IN (SELECT s.machine FROM machine_self s)
AND NOT EXISTS (SELECT 1 FROM server_apps a WHERE a.machine = machines.id AND a.state != 'draft')
AND NOT EXISTS (SELECT 1 FROM server_apps_away w WHERE w.machine = machines.id AND w.way = 'out');

-- name: MachineRemove :execrows
UPDATE machines SET state = 'removed', exit_on = 0, facts = '', networks = '', removed_at = ?
WHERE machines.id = ? AND state != 'removed' AND machines.id NOT IN (SELECT s.machine FROM machine_self s);

-- name: MachineAddressesTaken :many
SELECT address FROM machines WHERE state != 'removed' OR removed_at > ? ORDER BY address;

-- name: MachineCodeAdd :exec
INSERT INTO machine_codes (id, public_key, address, created_at, expires_at) VALUES (?, ?, ?, ?, ?);

-- name: MachineCodeGet :one
SELECT * FROM machine_codes WHERE id = ?;

-- name: MachineCodeOfKey :one
SELECT * FROM machine_codes WHERE public_key = ?;

-- name: MachineCodesLive :many
SELECT * FROM machine_codes WHERE expires_at > ? ORDER BY address LIMIT 100;

-- name: MachineCodeUse :execrows
UPDATE machine_codes SET machine = sqlc.arg(machine), used_at = sqlc.arg(now) WHERE public_key = sqlc.arg(public_key) AND machine = '' AND expires_at > sqlc.arg(now);

-- name: MachineCodeDrop :execrows
DELETE FROM machine_codes WHERE id = ? AND machine = '';

-- name: MachineCodesDropOf :exec
DELETE FROM machine_codes WHERE machine = ? AND machine != '';

-- name: MachineCodesPrune :exec
DELETE FROM machine_codes WHERE expires_at < ?;

-- name: PhonePlaced :one
SELECT machine, placement FROM devices WHERE id = ?;

-- name: PhonePlace :execrows
UPDATE devices SET machine = sqlc.arg(machine), placement = max(placed_last, placement) + 1 WHERE id = sqlc.arg(id) AND data_id = '' AND machine != sqlc.arg(machine);

-- name: PhoneKeep :exec
UPDATE devices SET machine = sqlc.arg(machine), placement = sqlc.arg(placement), placed_last = max(placed_last, CAST(sqlc.arg(last) AS INTEGER)) WHERE id = sqlc.arg(id);

-- name: PhoneLost :execrows
UPDATE devices SET machine = '', placement = max(placed_last, placement) + 1, state = 'stopped', data_id = '', peer_uid = NULL, zone = '', maintenance = '' WHERE machine = ? AND machine != '';

-- name: PhoneFree :execrows
UPDATE devices SET machine = '', placement = max(placed_last, placement) + 1, state = 'stopped', data_id = '', peer_uid = NULL, zone = '', maintenance = ''
WHERE machine != '' AND NOT EXISTS (SELECT 1 FROM machines m WHERE m.id = devices.machine AND m.state != 'removed')
AND NOT EXISTS (SELECT 1 FROM ways_back w WHERE w.thing = 'phone' AND w.delete_at > 0 AND w.machine != devices.machine);

-- name: PhoneFillGet :one
SELECT * FROM phone_fills WHERE machine = ? AND entry = ? AND target = ?;

-- name: PhoneFillAsk :exec
INSERT INTO phone_fills (machine, entry, target, asked_at) VALUES (?, ?, ?, ?)
ON CONFLICT (machine, entry, target) DO UPDATE SET asked_at = excluded.asked_at;

-- name: PhoneFillAllow :execrows
UPDATE phone_fills SET allowed_at = ? WHERE machine = ? AND entry = ? AND target = ?;

-- name: PhoneFillSent :execrows
UPDATE phone_fills SET sent_at = ? WHERE machine = ? AND entry = ? AND target = ? AND allowed_at > 0;

-- name: PhoneFillDone :execrows
UPDATE phone_fills SET filled_at = ? WHERE machine = ? AND entry = ? AND target = ? AND sent_at > 0;

-- name: PhoneFillsSince :many
SELECT * FROM phone_fills WHERE machine = ? AND asked_at > ? ORDER BY asked_at DESC, entry, target LIMIT 200;

-- name: PhoneFillsCount :one
SELECT count(DISTINCT f.entry) FROM phone_fills f JOIN machines m ON m.id = f.machine
WHERE f.machine = sqlc.arg(machine) AND f.asked_at > max(m.fills_from, CAST(sqlc.arg(since) AS INTEGER));

-- name: PhoneFillsForget :exec
DELETE FROM phone_fills WHERE machine = ?;

-- name: MachineFillsStop :execrows
UPDATE machines SET fills_stopped_at = ? WHERE id = ? AND state != 'removed' AND fills_stopped_at = 0;

-- name: MachineFillsAllow :execrows
UPDATE machines SET fills_stopped_at = 0, fills_from = ? WHERE id = ? AND state != 'removed';
