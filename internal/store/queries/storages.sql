-- name: StoragePlaceAdd :exec
INSERT INTO storage_places (id, name, kind, state, machine, disk, image, provider, address, region, access_key, secret, only_bucket, can, created_at, follows)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: StoragePlaces :many
SELECT * FROM storage_places ORDER BY created_at, id;

-- name: StoragePlaceGet :one
SELECT * FROM storage_places WHERE id = ?;

-- name: StoragePlaceFollowed :execrows
UPDATE storage_places SET follows = '' WHERE id = ?;

-- name: StoragePlaceReady :execrows
UPDATE storage_places SET state = 'ready', can = ? WHERE id = ?;

-- name: StoragePlaceName :execrows
UPDATE storage_places SET name = ? WHERE id = ?;

-- name: StoragePlaceCan :execrows
UPDATE storage_places SET can = ? WHERE id = ?;

-- name: StoragePlaceKeys :execrows
UPDATE storage_places SET address = ?, region = ?, access_key = ?, secret = ?, can = ? WHERE id = ?;

-- name: StoragePlaceImage :execrows
UPDATE storage_places SET image = ? WHERE id = ?;

-- name: StoragePlaceNotUsual :exec
UPDATE storage_places SET usual = 0 WHERE usual = 1;

-- name: StoragePlaceUsual :execrows
UPDATE storage_places SET usual = 1 WHERE id = ?;

-- name: StoragePlaceDelete :execrows
DELETE FROM storage_places WHERE storage_places.id = sqlc.arg(id)
AND NOT EXISTS (SELECT 1 FROM storage_buckets b WHERE b.storage = storage_places.id)
AND NOT EXISTS (SELECT 1 FROM storage_moves m WHERE m.step != 'ended' AND storage_places.id IN (m.from_storage, m.to_storage));

-- name: StorageBucketAdd :exec
INSERT INTO storage_buckets (name, app, app_title, slot, ask, state, storage, bucket, backup, created_at)
VALUES (?, ?, ?, ?, ?, 'making', ?, ?, ?, ?);

-- name: StorageBuckets :many
SELECT * FROM storage_buckets ORDER BY name;

-- name: StorageBucketGet :one
SELECT * FROM storage_buckets WHERE name = ?;

-- name: StorageBucketsOfApp :many
SELECT * FROM storage_buckets WHERE app = ? AND app_gone_at = 0 ORDER BY slot;

-- name: StorageBucketReady :execrows
UPDATE storage_buckets SET state = 'ready' WHERE name = ?;

-- name: StorageBucketClosed :execrows
UPDATE storage_buckets SET closed = ? WHERE name = ?;

-- name: StorageBucketSwitch :execrows
UPDATE storage_buckets SET storage = sqlc.arg(to_storage), bucket = sqlc.arg(to_bucket), gen = gen + 1
WHERE name = sqlc.arg(name) AND storage = sqlc.arg(from_storage) AND bucket = sqlc.arg(from_bucket) AND gen = sqlc.arg(gen);

-- name: StorageBucketAsked :execrows
UPDATE storage_buckets SET asked = 1 WHERE name = ?;

-- name: StorageBucketAskedOpen :execrows
UPDATE storage_buckets SET asked_open = 1 WHERE name = ?;

-- name: StorageBucketBackup :execrows
UPDATE storage_buckets SET backup = ? WHERE name = ?;

-- name: StorageBucketMeasured :execrows
UPDATE storage_buckets SET bytes = ?, files = ?, measured_at = ? WHERE name = ?;

-- name: StorageBucketsLeft :execrows
UPDATE storage_buckets SET app_gone_at = sqlc.arg(now) WHERE app = sqlc.arg(app) AND app_gone_at = 0;

-- name: StorageBucketDelete :execrows
DELETE FROM storage_buckets WHERE name = ?;

-- name: StorageKeyAdd :exec
INSERT INTO storage_keys (id, secret, kind, name, app, rights, ends_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: StorageKeys :many
SELECT * FROM storage_keys ORDER BY created_at, id;

-- name: StorageKeyOfApp :one
SELECT * FROM storage_keys WHERE app = ? AND kind = 'app';

-- name: StorageKeyRights :execrows
UPDATE storage_keys SET rights = ? WHERE id = ?;

-- name: StorageKeyUsed :execrows
UPDATE storage_keys SET used_at = ?, used_from = ? WHERE id = ?;

-- name: StorageKeyDelete :execrows
DELETE FROM storage_keys WHERE id = ?;

-- name: StorageMoveAdd :exec
INSERT INTO storage_moves (id, bucket, from_storage, from_bucket, to_storage, to_bucket, back, step, data, began_at, step_at)
VALUES (sqlc.arg(id), sqlc.arg(bucket), sqlc.arg(from_storage), sqlc.arg(from_bucket), sqlc.arg(to_storage), sqlc.arg(to_bucket), sqlc.arg(back), sqlc.arg(step), sqlc.arg(data), sqlc.arg(now), sqlc.arg(now));

-- name: StorageMoves :many
SELECT * FROM storage_moves WHERE step != 'ended' ORDER BY began_at, id;

-- name: StorageMoveGet :one
SELECT * FROM storage_moves WHERE id = ?;

-- name: StorageMoveOfBucket :one
SELECT * FROM storage_moves WHERE bucket = ? ORDER BY began_at DESC, rowid DESC LIMIT 1;

-- name: StorageMoveStep :execrows
UPDATE storage_moves SET step_at = CASE WHEN step = sqlc.arg(step) THEN step_at ELSE sqlc.arg(now) END, step = sqlc.arg(step), code = sqlc.arg(code), data = sqlc.arg(data)
WHERE id = sqlc.arg(id);

-- name: StorageMovePaused :execrows
UPDATE storage_moves SET paused = ? WHERE id = ?;

-- name: StorageMoveSwitched :execrows
UPDATE storage_moves SET step = 'open', code = '', old = 'there', switched_at = sqlc.arg(now), step_at = sqlc.arg(now), until_at = sqlc.arg(until) WHERE id = sqlc.arg(id);

-- name: StorageMoveOld :execrows
UPDATE storage_moves SET old = ? WHERE id = ?;

-- name: StorageMoveEnd :execrows
UPDATE storage_moves SET step = 'ended', old = '', ended_at = sqlc.arg(now), step_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: StorageBucketRename :execrows
UPDATE storage_buckets SET bucket = ? WHERE name = ? AND state = 'making';

-- name: StorageKeySecret :execrows
UPDATE storage_keys SET secret = ? WHERE id = ?;

-- name: StoragePlaceSecret :execrows
UPDATE storage_places SET secret = ? WHERE id = ?;

-- name: StorageMovesLeft :many
SELECT * FROM storage_moves WHERE step = 'ended' AND old = 'removing' ORDER BY began_at, id;

-- name: StorageMoveTurn :execrows
UPDATE storage_moves SET from_storage = to_storage, from_bucket = to_bucket, to_storage = from_storage, to_bucket = from_bucket, back = 1 - back,
  step = sqlc.arg(step), code = '', paused = 0, old = sqlc.arg(old), data = sqlc.arg(data), step_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: StorageMoveOver :execrows
UPDATE storage_moves SET step = 'over', code = '', old = sqlc.arg(old), data = sqlc.arg(data), until_at = 0, step_at = sqlc.arg(now),
  switched_at = sqlc.arg(switched) WHERE id = sqlc.arg(id);

-- name: StorageMoveLeave :execrows
UPDATE storage_moves SET step = 'ended', code = '', paused = 0, old = 'removing', ended_at = sqlc.arg(now), step_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: StorageMovesChanged :one
SELECT CAST(coalesce(max(max(switched_at, ended_at)), 0) AS INTEGER) FROM storage_moves WHERE switched_at > 0;

-- name: StorageBucketsHand :execrows
UPDATE storage_buckets SET app = sqlc.arg(after) WHERE app = sqlc.arg(before) AND app_gone_at = 0;

-- name: StorageKeysHand :execrows
UPDATE storage_keys SET app = sqlc.arg(after) WHERE app = sqlc.arg(before) AND kind = 'app';

-- name: StorageTold :many
SELECT notice FROM storage_told ORDER BY notice;

-- name: StorageTell :exec
INSERT INTO storage_told (notice) VALUES (?) ON CONFLICT (notice) DO NOTHING;

-- name: StorageUntell :exec
DELETE FROM storage_told WHERE notice = ?;
