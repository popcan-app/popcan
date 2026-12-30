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

-- name: SaveState :exec
UPDATE stats_state SET instance = ?, seq = ?, enabled = ?, began_at = ?, next_at = ?, erase_asked_at = ?, erased_at = ?, signed_at = ?,
  hold_until = ?, pop_id = ?, stopped_for = ?, boot = ? WHERE slot = 1;

-- name: CountOn :exec
INSERT INTO stats_totals (day, kind, name, total) VALUES (?, ?, ?, ?)
ON CONFLICT (day, kind, name) DO UPDATE SET total = min(stats_totals.total + excluded.total, 1000000000000);

-- name: Raise :exec
INSERT INTO stats_totals (day, kind, name, total, sent) VALUES (?, 'gauge', ?, ?, -1)
ON CONFLICT (day, kind, name) DO UPDATE SET total = max(stats_totals.total, excluded.total);

-- name: PutSent :exec
INSERT INTO stats_totals (day, kind, name, total, sent) VALUES (?, ?, ?, 0, ?)
ON CONFLICT (day, kind, name) DO UPDATE SET sent = excluded.sent;

-- name: Totals :many
SELECT * FROM stats_totals WHERE day >= sqlc.arg(first) AND day <= sqlc.arg(last) ORDER BY day, kind, name;

-- name: ForgetDays :exec
DELETE FROM stats_totals WHERE day < sqlc.arg(first) OR day > sqlc.arg(last);

-- name: ForgetUnsent :exec
DELETE FROM stats_totals WHERE sent <= 0;

-- name: LevelTotals :exec
UPDATE stats_totals SET total = sent;

-- name: PutOnce :exec
INSERT INTO stats_once (name, day) VALUES (?, ?) ON CONFLICT (name) DO NOTHING;

-- name: OnceNames :many
SELECT name FROM stats_once;

-- name: PutBatch :exec
INSERT INTO stats_batches (seq, body, made_at, sent_at) VALUES (?, ?, ?, ?)
ON CONFLICT (seq) DO UPDATE SET sent_at = excluded.sent_at;

-- name: WaitingBatch :one
SELECT * FROM stats_batches WHERE sent_at = 0 ORDER BY seq LIMIT 1;

-- name: SentBatches :many
SELECT * FROM stats_batches WHERE sent_at > 0 ORDER BY seq DESC LIMIT ?;

-- name: PutTried :exec
UPDATE stats_batches SET tried_at = ? WHERE seq = ? AND sent_at = 0;

-- name: GiveUpWaiting :exec
UPDATE stats_batches SET sent_at = tried_at WHERE sent_at = 0 AND tried_at > 0;

-- name: ForgetWaiting :exec
DELETE FROM stats_batches WHERE sent_at = 0;

-- name: ForgetOldBatches :exec
DELETE FROM stats_batches WHERE sent_at > 0 AND seq NOT IN (SELECT b.seq FROM stats_batches b WHERE b.sent_at > 0 ORDER BY b.seq DESC LIMIT ?);

-- name: ForgetSent :exec
DELETE FROM stats_batches WHERE sent_at > 0;

-- name: PutBody :exec
UPDATE stats_batches SET body = ? WHERE seq = ? AND sent_at = 0;

-- name: PutOwed :exec
INSERT INTO stats_owed (pop_id, asked_at, last_seq) VALUES (?, ?, ?)
ON CONFLICT (pop_id) DO UPDATE SET asked_at = excluded.asked_at, last_seq = excluded.last_seq;

-- name: Owed :one
SELECT * FROM stats_owed WHERE pop_id = ?;

-- name: AllOwed :many
SELECT * FROM stats_owed ORDER BY asked_at, pop_id;

-- name: HoldOwed :exec
UPDATE stats_owed SET fails = ?, hold_until = ? WHERE pop_id = ?;

-- name: ForgetOwed :exec
DELETE FROM stats_owed WHERE pop_id = ?;

-- name: ForgetAllOwed :exec
DELETE FROM stats_owed;

-- name: ForgetSentUntil :exec
DELETE FROM stats_batches WHERE sent_at > 0 AND seq <= ?;
