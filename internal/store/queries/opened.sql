-- name: AppChain :one
SELECT * FROM app_chains WHERE chain = ?;

-- name: AppChains :many
SELECT * FROM app_chains ORDER BY chain;

-- name: BeginAppChain :exec
INSERT INTO app_chains (chain, before, started_at) VALUES (?, ?, ?);

-- name: SetAppChainDisplays :exec
UPDATE app_chains SET displays = ? WHERE chain = ?;

-- name: EndAppChain :exec
DELETE FROM app_chains WHERE chain = ?;

-- name: OpenedApps :many
SELECT * FROM opened_apps ORDER BY app;

-- name: PutOpenedApp :exec
INSERT INTO opened_apps (app, chain, display, opened_at, over_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (app) DO UPDATE SET chain = excluded.chain, display = excluded.display, opened_at = excluded.opened_at, over_at = excluded.over_at;

-- name: EndOpenedApps :exec
UPDATE opened_apps SET over_at = ? WHERE chain = ? AND over_at = 0;

-- name: DropOpenedApp :exec
DELETE FROM opened_apps WHERE app = ?;
