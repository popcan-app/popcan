-- name: SignalInsert :execrows
INSERT INTO signals (id, kind, channel, ref, at, sender, recipient, mailbox, line, app, device, code, link_url, link_host, link_kind, excerpt, lure, addresses, hosts, link_risk)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
UPDATE signals SET consumed_by = sqlc.arg(work), consumed_at = sqlc.arg(at), chat = sqlc.arg(chat) WHERE id = sqlc.arg(id) AND work = sqlc.arg(work) AND consumed_by = '';

-- name: SignalsPrune :exec
DELETE FROM signals WHERE at < ?;

-- name: SignalCount :one
SELECT COUNT(*) FROM signals;

-- name: SignalLinkAsk :execrows
UPDATE signals SET ask = sqlc.arg(ask) WHERE id = sqlc.arg(id) AND ask = sqlc.arg(was) AND opened_at = sqlc.arg(opened_at);

-- name: SignalLinkOpen :execrows
UPDATE signals SET opened_at = sqlc.arg(at), strayed = '', ask = '' WHERE id = sqlc.arg(id) AND ask = sqlc.arg(was) AND opened_at = sqlc.arg(opened_at);

-- name: SignalLinkStrayed :exec
UPDATE signals SET strayed = sqlc.arg(strayed) WHERE id = sqlc.arg(id);

-- name: SignalsForget :exec
DELETE FROM signals WHERE
  (channel = 'mail' AND NOT EXISTS (SELECT 1 FROM mail_messages m WHERE m.id = signals.ref))
  OR (channel = 'sms' AND NOT EXISTS (SELECT 1 FROM tel_messages m WHERE m.id = signals.ref))
  OR (channel = 'call' AND substr(ref, 1, 3) = 'tc_' AND NOT EXISTS (SELECT 1 FROM tel_calls c WHERE c.id = substr(signals.ref, 1, instr(signals.ref || ':', ':') - 1)));
