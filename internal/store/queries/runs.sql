-- name: InsertRun :exec
INSERT INTO runs (id, ref, skill, function, caller, caller_kind, task_id, device, display, status, steps, logs, result, error, queued_at, started_at, finished_at, caller_id, work_id, params, failure, resume_of, profile, event, for_task, app_version, draft, chain)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET status = excluded.status, steps = excluded.steps, logs = excluded.logs, result = excluded.result,
  error = excluded.error, started_at = excluded.started_at, finished_at = excluded.finished_at, work_id = excluded.work_id, failure = excluded.failure, display = excluded.display, app_version = excluded.app_version;

-- name: GetRun :one
SELECT * FROM runs WHERE id = ?;

-- name: ListRuns :many
SELECT * FROM runs WHERE (CAST(sqlc.arg(skill) AS TEXT) = '' OR skill = sqlc.arg(skill)) AND (CAST(sqlc.arg(task_id) AS TEXT) = '' OR task_id = sqlc.arg(task_id))
AND (CAST(sqlc.arg(caller_id) AS TEXT) = '' OR caller_id = sqlc.arg(caller_id))
ORDER BY queued_at DESC, rowid DESC LIMIT sqlc.arg(lim);

-- name: ListRunsBefore :many
SELECT * FROM runs WHERE (CAST(sqlc.arg(caller_id) AS TEXT) = '' OR caller_id = sqlc.arg(caller_id))
AND queued_at <= sqlc.arg(at) AND (queued_at < sqlc.arg(at) OR id < CAST(sqlc.arg(id) AS TEXT))
ORDER BY queued_at DESC, id DESC LIMIT sqlc.arg(lim);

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

-- name: LastGoodRun :one
SELECT id, app_version, finished_at FROM runs WHERE skill = ? AND status = 'done' AND draft = 0 AND caller_kind <> 'visitor' AND finished_at > 0
ORDER BY queued_at DESC, rowid DESC LIMIT 1;

-- name: LastGoodAppVersion :one
SELECT app_version FROM runs WHERE ref = ? AND status = 'done' AND draft = 0 AND app_version <> '' AND finished_at > 0 AND finished_at <= sqlc.arg(until)
ORDER BY finished_at DESC, rowid DESC LIMIT 1;

-- name: RunsForReport :many
SELECT skill, status, failure, queued_at FROM runs
WHERE queued_at >= ? AND status IN ('done', 'failed') AND draft = 0 AND resume_of = '' AND caller_kind <> 'visitor';

-- name: RecentRuns :many
SELECT id, ref, skill, function, task_id, status, queued_at, started_at, finished_at FROM runs
WHERE caller_kind IN ('owner', 'token', 'task') AND draft = 0 AND status <> 'continued'
ORDER BY queued_at DESC, rowid DESC LIMIT ?;

-- name: OngoingRuns :many
SELECT id, ref, skill, function, task_id, status, queued_at, started_at, finished_at FROM runs
WHERE status IN ('queued', 'running', 'waiting') AND caller_kind IN ('owner', 'token', 'task') AND draft = 0
ORDER BY queued_at DESC, rowid DESC LIMIT ?;
