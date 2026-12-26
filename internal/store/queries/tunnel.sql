-- name: TunnelGet :one
SELECT * FROM tunnel WHERE id = 1;

-- name: TunnelAdd :exec
INSERT INTO tunnel (id, account, zone, zone_name, name, panel, pages, token_secret, old_origin, old_pages_origin, created_at)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: TunnelMade :exec
UPDATE tunnel SET tunnel = ?, panel_record = ?, pages_record = ?, key_secret = ?, ready = ? WHERE id = 1;

-- name: TunnelDrop :exec
DELETE FROM tunnel;

-- name: TunnelTryGet :one
SELECT * FROM tunnel_try WHERE id = 1;

-- name: TunnelTryPut :exec
INSERT OR REPLACE INTO tunnel_try (id, doing, code, at) VALUES (1, ?, ?, ?);

-- name: TunnelTryDrop :exec
DELETE FROM tunnel_try;

-- name: TunnelApps :exec
UPDATE tunnel SET apps = ?, old_apps_origin = ? WHERE id = 1;

-- name: TunnelToken :exec
UPDATE tunnel SET token_secret = ? WHERE id = 1;

-- name: TunnelNames :many
SELECT * FROM tunnel_names ORDER BY host;

-- name: TunnelNameGet :one
SELECT * FROM tunnel_names WHERE host = ?;

-- name: TunnelNamePut :exec
INSERT OR REPLACE INTO tunnel_names (host, app, record, taken) VALUES (?, ?, ?, ?);

-- name: TunnelNameDrop :exec
DELETE FROM tunnel_names WHERE host = ?;
