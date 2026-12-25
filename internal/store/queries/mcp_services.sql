-- name: ListMCPServices :many
SELECT * FROM mcp_services ORDER BY name;

-- name: GetMCPService :one
SELECT * FROM mcp_services WHERE name = ?;

-- name: CountMCPServices :one
SELECT COUNT(*) FROM mcp_services;

-- name: InsertMCPService :exec
INSERT INTO mcp_services (id, name, title, description, enabled, tools, per_minute, per_day, sends_per_day, created_at, updated_at, module, checked_at, check_run, check_error, check_next, check_class)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateMCPService :execrows
UPDATE mcp_services SET title = ?, description = ?, enabled = ?, tools = ?, per_minute = ?, per_day = ?, sends_per_day = ?, updated_at = ? WHERE id = ?;

-- name: PutMCPServiceCheck :exec
UPDATE mcp_services SET checked_at = ?, check_run = ?, check_error = ?, check_class = ?, check_next = ? WHERE id = ?;

-- name: DeleteMCPService :exec
DELETE FROM mcp_services WHERE id = ?;

-- name: ListMCPServiceKeys :many
SELECT * FROM mcp_service_keys WHERE service = ? ORDER BY created_at, id;

-- name: InsertMCPServiceKey :exec
INSERT INTO mcp_service_keys (id, service, name, key_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: DeleteMCPServiceKey :execrows
DELETE FROM mcp_service_keys WHERE id = ? AND service = ?;

-- name: MCPServiceByKey :one
SELECT sqlc.embed(k), sqlc.embed(s) FROM mcp_service_keys AS k JOIN mcp_services AS s ON s.id = k.service WHERE k.key_hash = ?;

-- name: MCPServiceByKeyID :one
SELECT sqlc.embed(k), sqlc.embed(s) FROM mcp_service_keys AS k JOIN mcp_services AS s ON s.id = k.service WHERE k.id = ?;

-- name: UseMCPServiceKey :exec
UPDATE mcp_service_keys SET last_used_at = ?, expires_at = ?, warned = 0 WHERE id = ?;

-- name: StartListDay :exec
INSERT INTO list_calls (list, day, calls) VALUES (?, ?, 0) ON CONFLICT (list, day) DO NOTHING;

-- name: TakeListCall :execrows
UPDATE list_calls SET calls = calls + 1 WHERE list = ? AND day = ? AND calls < sqlc.arg(most);

-- name: ReturnListCall :exec
UPDATE list_calls SET calls = calls - 1 WHERE list = ? AND day = ? AND calls > 0;

-- name: ListCallsOn :one
SELECT CAST(COALESCE(SUM(calls), 0) AS INTEGER) FROM list_calls WHERE list = ? AND day = ?;

-- name: PruneListCalls :exec
DELETE FROM list_calls WHERE day < ?;

-- name: MCPServiceKeysEnding :many
SELECT sqlc.embed(k), sqlc.embed(s) FROM mcp_service_keys AS k JOIN mcp_services AS s ON s.id = k.service
WHERE k.warned = 0 AND k.expires_at > sqlc.arg(now) AND k.expires_at <= sqlc.arg(until) ORDER BY k.expires_at, k.id LIMIT 50;

-- name: WarnedMCPServiceKey :exec
UPDATE mcp_service_keys SET warned = 1 WHERE id = ?;
