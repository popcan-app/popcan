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
