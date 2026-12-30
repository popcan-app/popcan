-- name: State :one
SELECT * FROM stats_state WHERE slot = 1;

-- name: Begin :exec
INSERT INTO stats_state (slot, instance, began_at) VALUES (1, ?, ?) ON CONFLICT (slot) DO NOTHING;

-- name: LastSent :one
SELECT CAST(coalesce(max(sent_at), 0) AS INTEGER) FROM stats_batches;

-- name: ForgetState :exec
DELETE FROM stats_state;

-- name: ForgetTotals :exec
DELETE FROM stats_totals;

-- name: ForgetOnce :exec
DELETE FROM stats_once;

-- name: ForgetBatches :exec
DELETE FROM stats_batches;
