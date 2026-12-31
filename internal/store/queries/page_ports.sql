-- name: PagePorts :many
SELECT * FROM server_app_page_ports ORDER BY port;

-- name: PagePortsOf :many
SELECT * FROM server_app_page_ports WHERE app = ? ORDER BY service;

-- name: PagePortPut :exec
INSERT INTO server_app_page_ports (app, service, port) VALUES (sqlc.arg(app), sqlc.arg(service), sqlc.arg(port));
