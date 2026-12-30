-- name: AddUsage :exec
INSERT INTO usage (day, kind, subject, model, label, requests, failed, input, output, cached, written, cost, saved, seconds, plan_tokens, worth)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(day, kind, subject, model) DO UPDATE SET
  label = CASE WHEN excluded.label != '' THEN excluded.label ELSE usage.label END,
  requests = usage.requests + excluded.requests, failed = usage.failed + excluded.failed,
  input = usage.input + excluded.input, output = usage.output + excluded.output,
  cached = usage.cached + excluded.cached, written = usage.written + excluded.written,
  cost = usage.cost + excluded.cost, saved = usage.saved + excluded.saved,
  seconds = usage.seconds + excluded.seconds, plan_tokens = usage.plan_tokens + excluded.plan_tokens,
  worth = usage.worth + excluded.worth;

-- name: CountUsageRows :one
SELECT COUNT(*) FROM usage WHERE day = ?;

-- name: UsageRowExists :one
SELECT COUNT(*) FROM usage WHERE day = ? AND kind = ? AND subject = ? AND model = ?;

-- name: SumUsage :many
SELECT kind, subject, model, CAST(MAX(label) AS TEXT) AS label,
  CAST(SUM(requests) AS INTEGER) AS requests, CAST(SUM(failed) AS INTEGER) AS failed,
  CAST(SUM(input) AS INTEGER) AS input, CAST(SUM(output) AS INTEGER) AS output,
  CAST(SUM(cached) AS INTEGER) AS cached, CAST(SUM(written) AS INTEGER) AS written,
  CAST(SUM(cost) AS INTEGER) AS cost, CAST(SUM(saved) AS INTEGER) AS saved,
  CAST(SUM(seconds) AS INTEGER) AS seconds, CAST(SUM(plan_tokens) AS INTEGER) AS plan_tokens,
  CAST(SUM(worth) AS INTEGER) AS worth
FROM usage WHERE day >= ? GROUP BY kind, subject, model ORDER BY kind, subject, model LIMIT 2000;

-- name: DailyUsage :many
SELECT day, model, CAST(SUM(requests) AS INTEGER) AS requests, CAST(SUM(input) AS INTEGER) AS input,
  CAST(SUM(output) AS INTEGER) AS output, CAST(SUM(cached) AS INTEGER) AS cached,
  CAST(SUM(cost) AS INTEGER) AS cost, CAST(SUM(plan_tokens) AS INTEGER) AS plan_tokens,
  CAST(SUM(worth) AS INTEGER) AS worth
FROM usage WHERE kind = 'model' AND day >= ? GROUP BY day, model ORDER BY day, model LIMIT 2000;

-- name: TokensOnDay :one
SELECT CAST(COALESCE(SUM(input + output), 0) AS INTEGER) FROM usage WHERE kind = 'model' AND day = ?;

-- name: CostSince :one
SELECT CAST(COALESCE(SUM(cost), 0) AS INTEGER) AS cost, CAST(COALESCE(SUM(worth), 0) AS INTEGER) AS worth FROM usage WHERE kind = 'model' AND day >= ?;

-- name: NameChatUsage :exec
UPDATE usage SET label = ? WHERE kind = 'chat' AND subject = ? AND label != '';

-- name: ForgetChatUsage :exec
UPDATE usage SET label = '' WHERE kind = 'chat' AND subject = ?;

-- name: ForgetGoneChatsUsage :exec
UPDATE usage SET label = '' WHERE kind = 'chat' AND label != '' AND subject NOT IN (SELECT id FROM agent_chats);

-- name: PruneUsage :exec
DELETE FROM usage WHERE day < ?;

-- name: UsageHintSeen :one
SELECT CAST(COALESCE(MAX(seen_at), 0) AS INTEGER) FROM usage_hint;

-- name: SeeUsageHint :exec
INSERT INTO usage_hint (id, seen_at) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET seen_at = excluded.seen_at;
