-- name: SendInsert :exec
INSERT INTO agent_sends (id, channel, n, task, at) VALUES (?, ?, ?, ?, ?);

-- name: SendDelete :exec
DELETE FROM agent_sends WHERE id = ?;

-- name: SendCount :one
SELECT CAST(COALESCE(SUM(n), 0) AS INTEGER) FROM agent_sends
WHERE channel = sqlc.arg(channel) AND at > sqlc.arg(since) AND (at <= sqlc.arg(now) OR back_at = 0 OR back_at > sqlc.arg(since)) AND (CAST(sqlc.arg(task) AS TEXT) = '' OR task = sqlc.arg(task));

-- name: SendClockBack :exec
UPDATE agent_sends SET back_at = sqlc.arg(now) WHERE at > sqlc.arg(now) AND back_at = 0;

-- name: SendPrune :exec
DELETE FROM agent_sends WHERE at < ?;

-- name: SendTaskGet :one
SELECT l.limits, CAST(COALESCE(t.name, '') AS TEXT) AS name FROM task_send_limits AS l LEFT JOIN tasks AS t ON t.id = l.task WHERE l.task = ?;

-- name: SendTaskList :many
SELECT task, limits FROM task_send_limits WHERE gone_at = 0;

-- name: SendTaskPut :exec
INSERT INTO task_send_limits (task, limits) VALUES (?, ?)
ON CONFLICT (task) DO UPDATE SET limits = excluded.limits, gone_at = 0;

-- name: SendTaskDelete :exec
DELETE FROM task_send_limits WHERE task = ?;

-- name: SendTaskGone :exec
UPDATE task_send_limits SET gone_at = ? WHERE task = ? AND gone_at = 0;

-- name: SendTaskPrune :exec
DELETE FROM task_send_limits WHERE gone_at > 0 AND gone_at < ?;

-- name: SendWaiting :many
SELECT id, ask, created_at FROM inbox_items WHERE task_id = ? AND task_id != '' AND status = 'pending' AND ask != '' ORDER BY created_at, id LIMIT 50;
