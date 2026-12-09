-- name: GetEndpoint :one
SELECT seed FROM endpoint WHERE id = 1;

-- name: PutEndpoint :exec
INSERT INTO endpoint (id, seed, created_at) VALUES (1, ?, ?) ON CONFLICT (id) DO NOTHING;

-- name: ListServers :many
SELECT * FROM servers ORDER BY added_at, name;

-- name: PutServer :execrows
INSERT INTO servers (public_key, name, role, epoch, address, added_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (public_key) DO UPDATE SET name = excluded.name, epoch = excluded.epoch, address = excluded.address
WHERE servers.role = excluded.role;

-- name: DeleteServer :execrows
DELETE FROM servers WHERE public_key = ?;

-- name: MaxServerEpoch :one
SELECT CAST(COALESCE(MAX(epoch), 0) AS INTEGER) FROM servers;

-- name: GetServer :one
SELECT * FROM servers WHERE public_key = ?;

-- name: SetEndpoint :exec
UPDATE endpoint SET seed = ?, created_at = ? WHERE id = 1;

-- name: EndpointSince :one
SELECT created_at FROM endpoint WHERE id = 1;

-- name: RepinServer :execrows
UPDATE servers SET public_key = @next WHERE public_key = @prev;
