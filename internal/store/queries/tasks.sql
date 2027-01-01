-- name: InsertTask :exec
INSERT INTO tasks (id, name, kind, enabled, cron, event, ref, params, prompt, device, display, next_at, created_at, updated_at, token_id, agent, agent_label, agent_connection, profile, hook, source, source_key, model, every, outside, leave_open)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateTask :execrows
UPDATE tasks SET name = ?, kind = ?, enabled = ?, cron = ?, event = ?, ref = ?, params = ?, prompt = ?, device = ?, display = ?, next_at = ?, updated_at = ?, token_id = ?, agent = ?, agent_label = ?, agent_connection = ?, profile = ?, hook = ?, model = ?, every = ?, outside = ?, leave_open = ?
WHERE id = ?;

-- name: GetTask :one
SELECT * FROM tasks WHERE id = ?;

-- name: ListTasks :many
SELECT * FROM tasks ORDER BY created_at, id;

-- name: CountTasks :one
SELECT COUNT(*) FROM tasks;

-- name: CountAgentTasks :one
SELECT COUNT(*) FROM tasks WHERE agent = ?;

-- name: DeleteTask :execrows
DELETE FROM tasks WHERE id = ?;

-- name: DueTasks :many
SELECT * FROM tasks WHERE enabled = 1 AND cron != '' AND next_at > 0 AND next_at <= ? ORDER BY next_at, id LIMIT 100;

-- name: DueEveryTasks :many
SELECT * FROM tasks WHERE enabled = 1 AND every != '' AND next_at > sqlc.arg(from) AND next_at <= sqlc.arg(to) ORDER BY next_at, id LIMIT sqlc.arg(limit);

-- name: UpcomingTasks :many
SELECT * FROM tasks WHERE enabled = 1 AND next_at > 0 ORDER BY next_at, id LIMIT ?;

-- name: TasksByEvent :many
SELECT * FROM tasks WHERE enabled = 1 AND event = ? ORDER BY created_at, id LIMIT 100;

-- name: SetTaskNext :exec
UPDATE tasks SET next_at = ? WHERE id = ?;

-- name: SetTaskEnabled :execrows
UPDATE tasks SET enabled = ?, next_at = ?, updated_at = ?, rest_until = 0 WHERE id = ?;

-- name: SetTaskRest :exec
UPDATE tasks SET rest_until = ? WHERE id = ?;

-- name: SetTaskLast :exec
UPDATE tasks SET last_at = ?, last_status = ?, last_run_id = ? WHERE id = ?;

-- name: TasksBySkill :many
SELECT * FROM tasks WHERE instr(ref, '#') > 1 AND substr(ref, 1, instr(ref, '#') - 1) = sqlc.arg(slug) ORDER BY name, id;

-- name: TasksWithHook :many
SELECT * FROM tasks WHERE enabled = 1 AND hook != '' ORDER BY created_at, id;

-- name: TasksOfSource :many
SELECT * FROM tasks WHERE substr(source, 1, length(CAST(sqlc.arg(prefix) AS TEXT))) = CAST(sqlc.arg(prefix) AS TEXT) ORDER BY source, source_key;

-- name: SetTaskSource :exec
UPDATE tasks SET source = ?, source_key = ? WHERE id = ?;

-- name: SetTaskHook :exec
UPDATE tasks SET name = ?, hook = ?, updated_at = ? WHERE id = ?;

-- name: AddTaskEvent :execrows
INSERT OR IGNORE INTO task_events (task_id, event_id, kind, state, payload, chain, at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: QueuedTaskEvents :many
SELECT * FROM task_events WHERE state = 'queued' ORDER BY at, rowid LIMIT 1000;

-- name: CountQueuedTaskEvents :one
SELECT COUNT(*) FROM task_events WHERE task_id = ? AND state = 'queued';

-- name: StartTaskEvent :execrows
UPDATE task_events SET state = 'started', payload = '', started_at = ? WHERE task_id = ? AND event_id = ? AND state = 'queued';

-- name: RequeueTaskEvent :exec
UPDATE task_events SET state = 'queued', payload = ?, started_at = 0 WHERE task_id = ? AND event_id = ? AND state = 'started';

-- name: DropTaskEvent :exec
UPDATE task_events SET state = 'dropped', payload = '' WHERE task_id = ? AND event_id = ? AND state = 'queued';

-- name: DropTaskEvents :exec
UPDATE task_events SET state = 'dropped', payload = '' WHERE task_id = ? AND state = 'queued';

-- name: CountStartedTaskEvents :one
SELECT COUNT(*) FROM task_events WHERE (CAST(sqlc.arg(task_id) AS TEXT) = '' OR task_id = sqlc.arg(task_id)) AND started_at > sqlc.arg(since);

-- name: LastStartedTaskEvent :one
SELECT * FROM task_events WHERE task_id = ? AND started_at > 0 ORDER BY started_at DESC, rowid DESC LIMIT 1;

-- name: PruneTaskEvents :exec
DELETE FROM task_events WHERE state != 'queued' AND at < ?;

-- name: AddTaskSnapshot :exec
INSERT INTO task_snapshots (owner, run_id, data, at) VALUES (?, ?, ?, ?);

-- name: LastTaskSnapshots :many
SELECT * FROM task_snapshots WHERE owner = ? ORDER BY id DESC LIMIT ?;

-- name: PruneTaskSnapshots :exec
DELETE FROM task_snapshots WHERE id IN (SELECT s.id FROM task_snapshots s WHERE s.owner = sqlc.arg(owner) ORDER BY s.id DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: DeleteTaskSnapshots :exec
DELETE FROM task_snapshots WHERE owner = ?;

-- name: DeleteSkillSnapshots :exec
DELETE FROM task_snapshots WHERE substr(owner, 1, length(CAST(sqlc.arg(prefix) AS TEXT))) = CAST(sqlc.arg(prefix) AS TEXT);

-- name: EndTaskRepairs :exec
UPDATE tasks SET last_status = 'failed' WHERE last_status = 'awaiting-repair';

-- name: ScheduleSeed :one
SELECT seed FROM schedule_seed WHERE id = 1;
