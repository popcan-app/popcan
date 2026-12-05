-- name: GetDeviceNet :one
SELECT * FROM device_net WHERE device = ?;

-- name: ListDeviceNet :many
SELECT * FROM device_net ORDER BY device;

-- name: CreateDeviceNet :exec
INSERT INTO device_net (device, token) VALUES (?, ?) ON CONFLICT (device) DO NOTHING;

-- name: SetDeviceNetGeneration :exec
UPDATE device_net SET generation = ? WHERE device = ?;

-- name: SetDeviceNetResult :exec
UPDATE device_net SET applied = ?, error = ?, warnings = ?, applied_at = ? WHERE device = ?;

-- name: ListAppExits :many
SELECT * FROM app_exits WHERE device = ? ORDER BY package;

-- name: ListAllAppExits :many
SELECT * FROM app_exits ORDER BY device, package;

-- name: CountAppExits :one
SELECT COUNT(*) FROM app_exits WHERE device = ?;

-- name: PutAppExit :exec
INSERT INTO app_exits (device, package, exit, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (device, package) DO UPDATE SET exit = excluded.exit, updated_at = excluded.updated_at;

-- name: DeleteAppExit :exec
DELETE FROM app_exits WHERE device = ? AND package = ?;

-- name: CountDNSDomains :one
SELECT COUNT(*) FROM dns_daily WHERE day = ? AND device = ?;

-- name: HasDNSDomain :one
SELECT COUNT(*) FROM dns_daily WHERE day = ? AND device = ? AND domain = ?;

-- name: AddDNSDaily :exec
INSERT INTO dns_daily (day, device, domain, queries, blocked) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (day, device, domain) DO UPDATE SET queries = queries + excluded.queries, blocked = blocked + excluded.blocked;

-- name: AddDNSHourly :exec
INSERT INTO dns_hourly (day, hour, device, queries, blocked, total_ms) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (day, hour, device) DO UPDATE SET queries = queries + excluded.queries, blocked = blocked + excluded.blocked, total_ms = total_ms + excluded.total_ms;

-- name: DNSHours :many
SELECT hour, CAST(SUM(queries) AS INTEGER) AS queries, CAST(SUM(blocked) AS INTEGER) AS blocked, CAST(SUM(total_ms) AS INTEGER) AS total_ms
FROM dns_hourly WHERE day = sqlc.arg(day) AND (sqlc.arg(device) = '' OR device = sqlc.arg(device))
GROUP BY hour ORDER BY hour;

-- name: DNSDomains :many
SELECT domain, CAST(SUM(queries) AS INTEGER) AS queries, CAST(SUM(blocked) AS INTEGER) AS blocked
FROM dns_daily WHERE day = sqlc.arg(day) AND (sqlc.arg(device) = '' OR device = sqlc.arg(device))
GROUP BY domain ORDER BY SUM(queries) DESC, domain
LIMIT sqlc.arg(lim) OFFSET sqlc.arg(off);

-- name: DNSDomainsTotal :one
SELECT COUNT(DISTINCT domain) FROM dns_daily WHERE day = sqlc.arg(day) AND (sqlc.arg(device) = '' OR device = sqlc.arg(device));

-- name: PruneDNSDaily :exec
DELETE FROM dns_daily WHERE day < ?;

-- name: PruneDNSHourly :exec
DELETE FROM dns_hourly WHERE day < ?;

-- name: AddNetDaily :exec
INSERT INTO net_daily (day, device, exit, bytes, connections) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (day, device, exit) DO UPDATE SET bytes = bytes + excluded.bytes, connections = connections + excluded.connections;

-- name: NetToday :many
SELECT exit, CAST(SUM(bytes) AS INTEGER) AS bytes, CAST(SUM(connections) AS INTEGER) AS connections
FROM net_daily WHERE day = sqlc.arg(day) AND (sqlc.arg(device) = '' OR device = sqlc.arg(device))
GROUP BY exit ORDER BY SUM(bytes) DESC, exit;

-- name: PruneNetDaily :exec
DELETE FROM net_daily WHERE day < ?;

-- name: AddRuleHits :exec
INSERT INTO rule_daily (day, rule, hits) VALUES (?, ?, ?)
ON CONFLICT (day, rule) DO UPDATE SET hits = hits + excluded.hits;

-- name: RuleHits :many
SELECT rule, hits FROM rule_daily WHERE day = ? ORDER BY rule;

-- name: PruneRuleDaily :exec
DELETE FROM rule_daily WHERE day < ?;

-- name: ListBlocklists :many
SELECT * FROM blocklists ORDER BY id;

-- name: PutBlocklist :exec
INSERT INTO blocklists (id, sha256, domains, updated_at, error) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET sha256 = excluded.sha256, domains = excluded.domains, updated_at = excluded.updated_at, error = excluded.error;

-- name: SetBlocklistError :exec
INSERT INTO blocklists (id, error, updated_at) VALUES (?, ?, ?)
ON CONFLICT (id) DO UPDATE SET error = excluded.error;
