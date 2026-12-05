-- name: CountAudit :one
SELECT COUNT(*) FROM audit;

-- name: ListAuditAfter :many
SELECT * FROM audit WHERE id > ? ORDER BY id LIMIT ?;

-- name: PruneAudit :execrows
DELETE FROM audit WHERE at < ?;

-- name: PruneRunsBefore :execrows
DELETE FROM runs WHERE status NOT IN ('queued', 'running') AND queued_at < ?;

-- name: CountRunsBefore :one
SELECT COUNT(*) FROM runs WHERE status NOT IN ('queued', 'running') AND queued_at < ?;

-- name: ClearRunArtifacts :execrows
UPDATE runs SET steps = '[]', logs = '[]', result = ''
WHERE status NOT IN ('queued', 'running') AND (steps <> '[]' OR logs <> '[]' OR result <> '')
AND (SELECT COUNT(*) FROM runs AS newer WHERE newer.skill = runs.skill AND (newer.queued_at > runs.queued_at OR (newer.queued_at = runs.queued_at AND newer.id > runs.id))) >= CAST(sqlc.arg(keep) AS INTEGER);

-- name: RunArtifactBytes :one
SELECT CAST(COALESCE(SUM(LENGTH(steps) + LENGTH(logs) + LENGTH(result)), 0) AS INTEGER) FROM runs;

-- name: RunBytesBefore :one
SELECT CAST(COALESCE(SUM(LENGTH(steps) + LENGTH(logs) + LENGTH(result) + LENGTH(error) + 200), 0) AS INTEGER) FROM runs WHERE status NOT IN ('queued', 'running') AND queued_at < ?;

-- name: RunArtifactsBeyond :one
SELECT COUNT(*) AS runs, CAST(COALESCE(SUM(LENGTH(steps) + LENGTH(logs) + LENGTH(result)), 0) AS INTEGER) AS bytes FROM runs
WHERE status NOT IN ('queued', 'running') AND (steps <> '[]' OR logs <> '[]' OR result <> '')
AND (SELECT COUNT(*) FROM runs AS newer WHERE newer.skill = runs.skill AND (newer.queued_at > runs.queued_at OR (newer.queued_at = runs.queued_at AND newer.id > runs.id))) >= CAST(sqlc.arg(keep) AS INTEGER);

-- name: CountAuditBefore :one
SELECT COUNT(*) FROM audit WHERE at < ?;
