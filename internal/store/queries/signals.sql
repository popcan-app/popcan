-- name: SignalInsert :execrows
INSERT INTO signals (id, kind, channel, ref, at, sender, recipient, mailbox, line, app, device, code, link_url, link_host, link_kind, excerpt, lure, addresses, hosts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (channel, ref) DO NOTHING;

-- name: SignalGet :one
SELECT * FROM signals WHERE id = ?;

-- name: SignalsSince :many
SELECT * FROM signals WHERE at >= sqlc.arg(since) ORDER BY at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: SignalsUnassigned :many
SELECT * FROM signals WHERE at >= sqlc.arg(since) AND work = '' AND consumed_by = '' ORDER BY at, id LIMIT sqlc.arg(lim);

-- name: SignalAssign :execrows
UPDATE signals SET work = sqlc.arg(work), score = sqlc.arg(score), why = sqlc.arg(why) WHERE id = sqlc.arg(id) AND work = '';

-- name: SignalClaim :execrows
UPDATE signals SET consumed_by = sqlc.arg(work), consumed_at = sqlc.arg(at) WHERE id = sqlc.arg(id) AND work = sqlc.arg(work) AND consumed_by = '';

-- name: SignalsPrune :exec
DELETE FROM signals WHERE at < ?;

-- name: SignalCount :one
SELECT COUNT(*) FROM signals;
