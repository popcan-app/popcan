-- name: PackSourceList :many
SELECT * FROM pack_sources ORDER BY created_at, id;

-- name: PackSourceGet :one
SELECT * FROM pack_sources WHERE id = ?;

-- name: PackSourceCount :one
SELECT COUNT(*) FROM pack_sources;

-- name: PackSourceCreate :exec
INSERT INTO pack_sources (id, name, address, access, secret, public_key, host_key, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: PackSourceOffSet :execrows
UPDATE pack_sources SET is_off = ? WHERE id = ?;

-- name: PackSourceHostKeySet :execrows
UPDATE pack_sources SET host_key = ? WHERE id = ?;

-- name: PackSourceRead :execrows
UPDATE pack_sources SET commit_hash = ?, read_at = ?, error = '' WHERE id = ?;

-- name: PackSourceErrorSet :execrows
UPDATE pack_sources SET error = ? WHERE id = ?;

-- name: PackSourceDelete :execrows
DELETE FROM pack_sources WHERE id = ?;

-- name: PackForkGet :one
SELECT * FROM pack_forks WHERE source = ?;

-- name: PackForkPut :exec
INSERT INTO pack_forks (source, address, login, secret, public_key, host_key, refused_key) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (source) DO UPDATE SET address = excluded.address, login = excluded.login, secret = excluded.secret, public_key = excluded.public_key, host_key = excluded.host_key, refused_key = excluded.refused_key;

-- name: PackForkHostKeySet :execrows
UPDATE pack_forks SET host_key = ?, refused_key = ? WHERE source = ?;

-- name: PackForkDelete :execrows
DELETE FROM pack_forks WHERE source = ?;

-- name: PackList :many
SELECT * FROM packs ORDER BY id;

-- name: PackGet :one
SELECT * FROM packs WHERE id = ?;

-- name: PackPut :exec
INSERT INTO packs (id, source, source_name, version, digest, commit_hash, header, base_ref, state, step, code, stopped, run_anyway, next, added_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET source = excluded.source, source_name = excluded.source_name, version = excluded.version, digest = excluded.digest,
  commit_hash = excluded.commit_hash, header = excluded.header, base_ref = excluded.base_ref, state = excluded.state, step = excluded.step,
  code = excluded.code, stopped = excluded.stopped, run_anyway = excluded.run_anyway, next = excluded.next, updated_at = excluded.updated_at;

-- name: PackStepSet :execrows
UPDATE packs SET state = ?, step = ?, code = ?, updated_at = ? WHERE id = ?;

-- name: PackStoppedSet :execrows
UPDATE packs SET state = ?, stopped = ?, run_anyway = ?, updated_at = ? WHERE id = ?;

-- name: PackNextSet :execrows
UPDATE packs SET next = ? WHERE id = ?;

-- name: PackDelete :execrows
DELETE FROM packs WHERE id = ?;

-- name: PackSeen :exec
INSERT INTO pack_seen (source, pack, version, digest, seen_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (source, pack, version) DO NOTHING;

-- name: PackSeenGet :one
SELECT * FROM pack_seen WHERE source = ? AND pack = ? AND version = ?;

-- name: PackSeenNewest :one
SELECT * FROM pack_seen WHERE source = ? AND pack = ? ORDER BY version DESC LIMIT 1;

-- name: PackSeenForget :exec
DELETE FROM pack_seen WHERE source = ?;

-- name: PackWithdrawnPut :exec
INSERT INTO pack_withdrawn (source, pack, version, why, on_day) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (source, pack, version) DO UPDATE SET why = excluded.why, on_day = excluded.on_day;

-- name: PackWithdrawnList :many
SELECT * FROM pack_withdrawn WHERE source = ? ORDER BY pack, version;

-- name: PackWithdrawnForget :exec
DELETE FROM pack_withdrawn WHERE source = ?;

-- name: PackShareCreate :exec
INSERT INTO pack_shares (id, pack, state, created_at) VALUES (?, ?, ?, ?);

-- name: PackShareGet :one
SELECT * FROM pack_shares WHERE id = ?;

-- name: PackShareOf :one
SELECT * FROM pack_shares WHERE pack = ? ORDER BY created_at DESC, id LIMIT 1;

-- name: PackShareStateSet :execrows
UPDATE pack_shares SET state = ? WHERE id = ?;

-- name: PackSharePrune :execrows
DELETE FROM pack_shares WHERE created_at < sqlc.arg(before);

-- name: PackShareDelete :execrows
DELETE FROM pack_shares WHERE id = ?;

-- name: PackWorkGet :one
SELECT * FROM pack_work WHERE pack = ? AND kind = ?;

-- name: PackWorkPut :exec
INSERT INTO pack_work (pack, kind, about, files) VALUES (?, ?, ?, ?)
ON CONFLICT (pack, kind) DO UPDATE SET about = excluded.about, files = excluded.files;

-- name: PackWorkAboutSet :execrows
UPDATE pack_work SET about = ? WHERE pack = ? AND kind = ?;

-- name: PackWorkDelete :exec
DELETE FROM pack_work WHERE pack = ? AND kind = ?;

-- name: PackWorkForget :exec
DELETE FROM pack_work WHERE pack = ?;
