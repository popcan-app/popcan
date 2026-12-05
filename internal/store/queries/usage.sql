-- name: AddUsage :exec
INSERT INTO usage (day, kind, subject, model, label, requests, failed, input, output, cached, seconds)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(day, kind, subject, model) DO UPDATE SET
  label = CASE WHEN excluded.label != '' THEN excluded.label ELSE usage.label END,
  requests = usage.requests + excluded.requests, failed = usage.failed + excluded.failed,
  input = usage.input + excluded.input, output = usage.output + excluded.output,
  cached = usage.cached + excluded.cached, seconds = usage.seconds + excluded.seconds;

-- name: CountUsageRows :one
SELECT COUNT(*) FROM usage WHERE day = ?;

-- name: UsageRowExists :one
SELECT COUNT(*) FROM usage WHERE day = ? AND kind = ? AND subject = ? AND model = ?;

-- name: SumUsage :many
SELECT kind, subject, model, CAST(MAX(label) AS TEXT) AS label,
  CAST(SUM(requests) AS INTEGER) AS requests, CAST(SUM(failed) AS INTEGER) AS failed,
  CAST(SUM(input) AS INTEGER) AS input, CAST(SUM(output) AS INTEGER) AS output,
  CAST(SUM(cached) AS INTEGER) AS cached, CAST(SUM(seconds) AS INTEGER) AS seconds
FROM usage WHERE day >= ? GROUP BY kind, subject, model ORDER BY kind, subject, model LIMIT 2000;

-- name: DailyUsage :many
SELECT day, model, CAST(SUM(requests) AS INTEGER) AS requests, CAST(SUM(input) AS INTEGER) AS input,
  CAST(SUM(output) AS INTEGER) AS output, CAST(SUM(cached) AS INTEGER) AS cached
FROM usage WHERE kind = 'model' AND day >= ? GROUP BY day, model ORDER BY day, model LIMIT 2000;

-- name: TokensOnDay :one
SELECT CAST(COALESCE(SUM(input + output), 0) AS INTEGER) FROM usage WHERE kind = 'model' AND day = ?;

-- name: PruneUsage :exec
DELETE FROM usage WHERE day < ?;
