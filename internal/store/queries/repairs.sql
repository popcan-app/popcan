-- name: InsertRepair :exec
INSERT INTO repairs (id, skill, ref, signature, tree, run, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: FinishRepair :exec
UPDATE repairs SET status = ?, chat = ?, fixed_tree = ?, resumed = ?, finished_at = ?, watch = ?, settled = ? WHERE id = ?;

-- name: RepairsSince :many
SELECT * FROM repairs WHERE skill = ? AND created_at >= ? ORDER BY created_at DESC LIMIT 50;

-- name: PruneRepairs :exec
DELETE FROM repairs WHERE created_at < ?;

-- name: FailInterruptedRepairs :exec
UPDATE repairs SET status = 'unfixed', finished_at = ? WHERE status = 'running';

-- name: SetRepairVerdict :execrows
UPDATE repairs SET verdict = ? WHERE id = ? AND status = 'running';

-- name: WatchedRepair :one
SELECT * FROM repairs WHERE ref = ? AND status = 'fixed' AND watch > 0 ORDER BY created_at DESC LIMIT 1;

-- name: TickRepairWatch :exec
UPDATE repairs SET watch = watch - 1 WHERE id = ? AND watch > 0;

-- name: MarkRepairRegressed :exec
UPDATE repairs SET watch = 0, regressed_at = ? WHERE id = ?;

-- name: GetRepairRetry :one
SELECT * FROM repair_retries WHERE task_id = ?;

-- name: PutRepairRetry :exec
INSERT INTO repair_retries (task_id, skill, ref, run, host, attempts, first_at, next_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (task_id) DO UPDATE SET skill = excluded.skill, ref = excluded.ref, run = excluded.run, host = excluded.host,
  attempts = excluded.attempts, first_at = excluded.first_at, next_at = excluded.next_at;

-- name: DeleteRepairRetry :exec
DELETE FROM repair_retries WHERE task_id = ?;

-- name: ListRepairRetries :many
SELECT * FROM repair_retries ORDER BY next_at, task_id LIMIT 500;

-- name: PruneRepairRetries :exec
DELETE FROM repair_retries WHERE first_at < ?;

-- name: GetRepair :one
SELECT * FROM repairs WHERE id = ?;

-- name: RepairByChat :one
SELECT * FROM repairs WHERE chat = ? ORDER BY created_at DESC LIMIT 1;

-- name: CountRepairsOfTree :one
SELECT count(*) FROM repairs WHERE skill = ? AND signature = ? AND tree = ? AND (settled = 1 OR verdict != '' OR status IN ('asked', 'running'));

-- name: AskedRepair :one
SELECT * FROM repairs WHERE run = ? AND status = 'asked' ORDER BY created_at DESC LIMIT 1;

-- name: CountRunningRepairs :one
SELECT count(*) FROM repairs WHERE ref = ? AND status = 'running';

-- name: EarlierRepairs :many
SELECT * FROM repairs WHERE ref = ? AND id <> ? AND status IN ('fixed', 'unfixed', 'flaky') ORDER BY created_at DESC, rowid DESC LIMIT ?;

-- name: RepairsForReport :many
SELECT r.skill, r.status, r.regressed_at, r.created_at, CAST(COALESCE(c.input_tokens + c.output_tokens, 0) AS INTEGER) AS tokens
FROM repairs AS r LEFT JOIN agent_chats AS c ON c.id = r.chat AND r.chat <> ''
WHERE r.created_at >= ? AND r.status IN ('fixed', 'unfixed');
