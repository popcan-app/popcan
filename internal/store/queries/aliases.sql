-- name: AliasServiceGet :one
SELECT * FROM alias_service WHERE id = 1;

-- name: AliasServiceSet :exec
INSERT INTO alias_service (id, service, secret, domain, created_at) VALUES (1, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET service = excluded.service, secret = excluded.secret, domain = excluded.domain, created_at = excluded.created_at, problem = '', problem_at = 0;

-- name: AliasServiceProblem :exec
UPDATE alias_service SET problem = ?, problem_at = ? WHERE id = 1;

-- name: AliasServiceDomain :execrows
UPDATE alias_service SET domain = ?, problem_at = CASE problem WHEN 'domain' THEN 0 ELSE problem_at END, problem = CASE problem WHEN 'domain' THEN '' ELSE problem END
WHERE id = 1;

-- name: AliasServiceDelete :exec
DELETE FROM alias_service WHERE id = 1;

-- name: AliasSiteGet :one
SELECT * FROM alias_sites WHERE site = ?;

-- name: AliasSiteSet :exec
INSERT INTO alias_sites (site, address, service, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT (site) DO UPDATE SET address = excluded.address, service = excluded.service, created_at = excluded.created_at;

-- name: AliasSiteDelete :exec
DELETE FROM alias_sites WHERE site = ?;

-- name: AliasSitesByAddress :many
SELECT * FROM alias_sites WHERE address IN (sqlc.slice(addresses)) ORDER BY site LIMIT 10;
