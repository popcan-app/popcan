-- name: InsertRun :exec
INSERT INTO runs (id, ref, skill, function, caller, caller_kind, task_id, device, display, status, steps, logs, result, error, queued_at, started_at, finished_at, caller_id, work_id, params, failure, resume_of, profile, event, for_task)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET status = excluded.status, steps = excluded.steps, logs = excluded.logs, result = excluded.result,
  error = excluded.error, started_at = excluded.started_at, finished_at = excluded.finished_at, work_id = excluded.work_id, failure = excluded.failure, display = excluded.display;

-- name: GetRun :one
SELECT * FROM runs WHERE id = ?;

-- name: ListRuns :many
SELECT * FROM runs WHERE (CAST(sqlc.arg(skill) AS TEXT) = '' OR skill = sqlc.arg(skill)) AND (CAST(sqlc.arg(task_id) AS TEXT) = '' OR task_id = sqlc.arg(task_id))
AND (CAST(sqlc.arg(caller_id) AS TEXT) = '' OR caller_id = sqlc.arg(caller_id))
ORDER BY queued_at DESC, rowid DESC LIMIT sqlc.arg(lim);

-- name: PruneRuns :exec
DELETE FROM runs WHERE id IN (SELECT id FROM runs WHERE caller_kind <> 'visitor' ORDER BY queued_at DESC, rowid DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: PruneVisitorRuns :exec
DELETE FROM runs WHERE id IN (SELECT id FROM runs WHERE caller_kind = 'visitor' ORDER BY queued_at DESC, rowid DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: FailInterruptedRuns :exec
UPDATE runs SET status = 'failed', error = 'interrupted by a restart', finished_at = ? WHERE status IN ('queued', 'running');

-- name: WaitingRuns :many
SELECT * FROM runs WHERE status = 'waiting' ORDER BY queued_at LIMIT 500;

-- name: LastRunsByRef :many
SELECT ref, status, finished_at, error FROM runs AS r WHERE r.ref IN (sqlc.slice(refs)) AND r.finished_at > 0
AND r.finished_at = (SELECT MAX(o.finished_at) FROM runs AS o WHERE o.ref = r.ref AND o.finished_at > 0 AND o.status NOT IN ('waiting', 'continued'))
AND r.status NOT IN ('waiting', 'continued');
