-- name: GetNetworkConfig :one
SELECT value FROM network_config WHERE key = ?;

-- name: PutNetworkConfig :exec
INSERT INTO network_config (key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

-- name: ListVPNExits :many
SELECT * FROM vpn_exits ORDER BY created_at, id;

-- name: PutVPNExit :exec
INSERT INTO vpn_exits (id, name, kind, config, enabled, created_at, country, tags) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, config = excluded.config, enabled = excluded.enabled, country = excluded.country, tags = excluded.tags;

-- name: DeleteVPNExit :execrows
DELETE FROM vpn_exits WHERE id = ?;
