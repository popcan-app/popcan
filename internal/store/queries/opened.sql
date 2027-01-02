-- name: AppChains :many
SELECT * FROM app_chains ORDER BY chain;

-- name: PutAppChain :exec
INSERT INTO app_chains (chain, chat, before, displays, claims) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (chain) DO UPDATE SET chat = excluded.chat, before = excluded.before, displays = excluded.displays, claims = excluded.claims;

-- name: DropAppChain :exec
DELETE FROM app_chains WHERE chain = ?;

-- name: OpenedApps :many
SELECT * FROM opened_apps ORDER BY app;

-- name: PutOpenedApp :exec
INSERT INTO opened_apps (app, chain, over_at) VALUES (?, ?, ?)
ON CONFLICT (app) DO UPDATE SET chain = excluded.chain, over_at = excluded.over_at;

-- name: DropOpenedApp :exec
DELETE FROM opened_apps WHERE app = ?;
