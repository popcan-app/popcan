-- name: ListWebhooks :many
SELECT * FROM webhooks ORDER BY created_at, rowid LIMIT 100;

-- name: GetWebhook :one
SELECT * FROM webhooks WHERE id = ?;

-- name: CountWebhooks :one
SELECT COUNT(*) FROM webhooks;

-- name: InsertWebhook :exec
INSERT INTO webhooks (id, name, host, events, enabled, secret_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdateWebhook :exec
UPDATE webhooks SET name = ?, host = ?, events = ?, enabled = ?, secret_id = ? WHERE id = ?;

-- name: DeleteWebhook :execrows
DELETE FROM webhooks WHERE id = ?;

-- name: DeleteWebhookDeliveries :exec
DELETE FROM webhook_deliveries WHERE webhook_id = ?;

-- name: WebhookStats :many
SELECT webhook_id, CAST(SUM(status = 'failed') AS INTEGER) AS failed, CAST(SUM(status = 'pending') AS INTEGER) AS pending,
  CAST(MAX(CASE WHEN status = 'ok' THEN created_at ELSE 0 END) AS INTEGER) AS last_ok
FROM webhook_deliveries WHERE created_at >= ? GROUP BY webhook_id;

-- name: CountPendingWebhookDeliveries :one
SELECT COUNT(*) FROM webhook_deliveries WHERE status = 'pending';

-- name: InsertWebhookDelivery :exec
INSERT INTO webhook_deliveries (id, webhook_id, event, body, next_at, created_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: DueWebhookDeliveries :many
SELECT * FROM webhook_deliveries WHERE status = 'pending' AND next_at <= ? ORDER BY next_at, rowid LIMIT ?;

-- name: SetWebhookDelivery :exec
UPDATE webhook_deliveries SET status = ?, attempts = ?, next_at = ?, error = ? WHERE id = ?;

-- name: PruneWebhookDeliveries :exec
DELETE FROM webhook_deliveries WHERE created_at < ?;
