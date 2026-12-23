-- name: ListModuleSources :many
SELECT * FROM module_sources WHERE skill = ? ORDER BY source;

-- name: ListAllModuleSources :many
SELECT * FROM module_sources ORDER BY skill, source;

-- name: GetModuleSource :one
SELECT * FROM module_sources WHERE skill = ? AND source = ?;

-- name: PlanModuleSource :exec
INSERT INTO module_sources (skill, source, tried_at, next_at, ran_with) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(skill, source) DO UPDATE SET tried_at = excluded.tried_at, next_at = excluded.next_at, ran_with = excluded.ran_with;

-- name: SetModuleSourceNext :exec
UPDATE module_sources SET next_at = ? WHERE skill = ? AND source = ?;

-- name: PutModuleSourceData :exec
INSERT INTO module_sources (skill, source, data, updated_at, tree, next_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(skill, source) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at, tree = excluded.tree, error = '', reason = '', class = '', attempts = 0, next_at = excluded.next_at;

-- name: PutModuleSourceFailure :exec
INSERT INTO module_sources (skill, source, error, reason, class, attempts, next_at) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(skill, source) DO UPDATE SET error = excluded.error, reason = excluded.reason, class = excluded.class, attempts = excluded.attempts, next_at = excluded.next_at;

-- name: DeleteModuleSource :exec
DELETE FROM module_sources WHERE skill = ? AND source = ?;

-- name: DeleteModuleSources :exec
DELETE FROM module_sources WHERE skill = ?;
