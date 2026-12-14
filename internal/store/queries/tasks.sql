-- name: InsertTask :exec
INSERT INTO tasks (id, name, kind, enabled, cron, event, ref, params, prompt, device, display, next_at, created_at, updated_at, token_id, agent, agent_label, agent_connection, profile)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateTask :execrows
UPDATE tasks SET name = ?, kind = ?, enabled = ?, cron = ?, event = ?, ref = ?, params = ?, prompt = ?, device = ?, display = ?, next_at = ?, updated_at = ?, token_id = ?, agent = ?, agent_label = ?, agent_connection = ?, profile = ?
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

-- name: UpcomingTasks :many
SELECT * FROM tasks WHERE enabled = 1 AND next_at > 0 ORDER BY next_at, id LIMIT ?;

-- name: TasksByEvent :many
SELECT * FROM tasks WHERE enabled = 1 AND event = ? ORDER BY created_at, id LIMIT 100;

-- name: SetTaskNext :exec
UPDATE tasks SET next_at = ? WHERE id = ?;

-- name: SetTaskEnabled :execrows
UPDATE tasks SET enabled = ?, next_at = ?, updated_at = ? WHERE id = ?;

-- name: SetTaskLast :exec
UPDATE tasks SET last_at = ?, last_status = ?, last_run_id = ? WHERE id = ?;

-- name: TasksBySkill :many
SELECT * FROM tasks WHERE instr(ref, '#') > 1 AND substr(ref, 1, instr(ref, '#') - 1) = sqlc.arg(slug) ORDER BY name, id;
