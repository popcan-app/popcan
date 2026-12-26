-- name: ServerJobCreate :exec
INSERT INTO server_jobs (id, thing, kind, step, data, status, actor, started_at) VALUES (?, ?, ?, ?, ?, 'running', ?, ?);

-- name: ServerJobGet :one
SELECT * FROM server_jobs WHERE id = ?;

-- name: ServerJobsRunning :many
SELECT * FROM server_jobs WHERE status = 'running' ORDER BY started_at, id;

-- name: ServerJobLast :one
SELECT * FROM server_jobs WHERE thing = ? ORDER BY status = 'running' DESC, started_at DESC, rowid DESC LIMIT 1;

-- name: ServerJobStep :execrows
UPDATE server_jobs SET step = ?, data = ? WHERE id = ? AND status = 'running';

-- name: ServerJobStop :execrows
UPDATE server_jobs SET stopping = 1 WHERE id = ? AND status = 'running';

-- name: ServerJobEnd :execrows
UPDATE server_jobs SET status = ?, code = ?, ended_at = ? WHERE id = ? AND status = 'running';

-- name: ServerJobPrune :execrows
DELETE FROM server_jobs WHERE status != 'running' AND ended_at < ?;

-- name: ServerJobsOf :many
SELECT * FROM server_jobs WHERE thing = ? ORDER BY started_at DESC, rowid DESC LIMIT 20;
