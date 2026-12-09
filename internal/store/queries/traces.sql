-- name: InsertTraceRecord :one
INSERT INTO trace_records (work, at, kind, data, blob, size) VALUES (?, ?, ?, ?, ?, ?) RETURNING id;

-- name: ListTraceRecords :many
SELECT * FROM trace_records WHERE work = sqlc.arg(work) AND id > sqlc.arg(after) ORDER BY id LIMIT sqlc.arg(lim);

-- name: GetTraceRecord :one
SELECT * FROM trace_records WHERE work = ? AND id = ?;

-- name: ListTraces :many
SELECT work, CAST(MIN(at) AS INTEGER) AS started_at, CAST(MAX(at) AS INTEGER) AS last_at, COUNT(*) AS records, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes
FROM trace_records GROUP BY work ORDER BY last_at DESC, work LIMIT sqlc.arg(lim);

-- name: TraceBytes :one
SELECT CAST(COALESCE(SUM(size), 0) AS INTEGER) FROM trace_records WHERE work = ?;

-- name: TotalTraceBytes :one
SELECT CAST(COALESCE(SUM(size), 0) AS INTEGER) FROM trace_records;

-- name: DeleteTrace :exec
DELETE FROM trace_records WHERE work = ?;

-- name: StaleTraces :many
SELECT t.work FROM (SELECT work, MAX(at) AS last_at FROM trace_records GROUP BY work) AS t WHERE t.last_at < CAST(sqlc.arg(before) AS INTEGER) ORDER BY t.last_at, t.work;

-- name: OldestTrace :one
SELECT work FROM trace_records GROUP BY work ORDER BY MAX(at), work LIMIT 1;
