-- A place is the time, the order within a second and the id of an event, so that places sort as events do.

-- name: ConversationRecent :many
WITH last AS (
  SELECT t.line_id, t.peer, (
    SELECT printf('%012d%012d', m.at, m.seq) || m.id FROM tel_messages m
    WHERE m.thread_id = t.id AND m.blocked_reason != 'blocked' ORDER BY m.at DESC, m.seq DESC LIMIT 1) AS place
  FROM tel_threads t WHERE CAST(sqlc.arg(line) AS TEXT) = '' OR t.line_id = sqlc.arg(line)
  UNION ALL
  SELECT c.line_id, c.peer, MAX(printf('%012d%012d', c.at, 0) || c.id) AS place
  FROM tel_calls c WHERE c.blocked_reason != 'blocked' AND (sqlc.arg(line) = '' OR c.line_id = sqlc.arg(line))
  GROUP BY c.line_id, c.peer
)
SELECT r.line_id, r.peer, CAST(r.place AS TEXT) AS place FROM (
  SELECT last.line_id, last.peer, MAX(last.place) AS place FROM last
  WHERE last.place IS NOT NULL
  GROUP BY last.line_id, last.peer
) r WHERE CAST(sqlc.arg(before) AS TEXT) = '' OR r.place < sqlc.arg(before)
ORDER BY r.place DESC LIMIT sqlc.arg(lim);

-- name: ConversationFind :many
WITH hit AS (
  SELECT t.line_id, t.peer, printf('%012d%012d', m.at, m.seq) || m.id AS place
  FROM tel_messages m JOIN tel_threads t ON t.id = m.thread_id
  WHERE (CAST(sqlc.arg(line) AS TEXT) = '' OR t.line_id = sqlc.arg(line))
    AND (CAST(sqlc.arg(filter) AS TEXT) = ''
      OR (sqlc.arg(filter) = 'unread' AND t.unread > 0 AND m.blocked_reason = '')
      OR (sqlc.arg(filter) = 'blocked' AND (m.blocked_reason != '' OR t.peer IN (SELECT number FROM tel_blocked))))
    AND (CAST(sqlc.arg(needle) AS TEXT) = '' OR instr(m.folded, sqlc.arg(needle)) > 0
      OR (CAST(sqlc.arg(digits) AS TEXT) != '' AND instr(t.peer, sqlc.arg(digits)) > 0)
      OR instr(CAST(sqlc.arg(peers) AS TEXT), char(10) || t.peer || char(10)) > 0)
  UNION ALL
  SELECT c.line_id, c.peer, printf('%012d%012d', c.at, 0) || c.id AS place
  FROM tel_calls c
  WHERE (sqlc.arg(line) = '' OR c.line_id = sqlc.arg(line))
    AND (sqlc.arg(filter) = ''
      OR (sqlc.arg(filter) = 'unread' AND c.seen = 0 AND c.direction = 'in' AND c.status IN ('missed', 'voicemail') AND c.wait = '')
      OR (sqlc.arg(filter) = 'missed' AND c.direction = 'in' AND c.status IN ('missed', 'busy', 'failed') AND c.wait = '')
      OR (sqlc.arg(filter) = 'voicemail' AND c.status = 'voicemail')
      OR (sqlc.arg(filter) = 'task' AND c.task_title != '')
      OR (sqlc.arg(filter) = 'blocked' AND (c.blocked_reason != '' OR c.peer IN (SELECT number FROM tel_blocked) OR '+' || c.peer IN (SELECT number FROM tel_blocked))))
    AND (sqlc.arg(needle) = ''
      OR (sqlc.arg(digits) != '' AND instr(c.peer, sqlc.arg(digits)) > 0)
      OR instr(sqlc.arg(peers), char(10) || c.peer || char(10)) > 0
      OR EXISTS (SELECT 1 FROM call_transcripts x WHERE x.call_id = c.id AND instr(x.folded, sqlc.arg(needle)) > 0))
)
SELECT r.line_id, r.peer, CAST(r.place AS TEXT) AS place FROM (
  SELECT hit.line_id, hit.peer, MAX(hit.place) AS place FROM hit
  GROUP BY hit.line_id, hit.peer
) r WHERE CAST(sqlc.arg(before) AS TEXT) = '' OR r.place < sqlc.arg(before)
ORDER BY r.place DESC LIMIT sqlc.arg(lim);

-- name: ConversationHead :one
SELECT
  CAST(COALESCE((SELECT t.id FROM tel_threads t WHERE t.line_id = sqlc.arg(line) AND t.peer = sqlc.arg(peer)), '') AS TEXT) AS thread,
  CAST(COALESCE((SELECT t.unread FROM tel_threads t WHERE t.line_id = sqlc.arg(line) AND t.peer = sqlc.arg(peer)), 0) AS INTEGER) AS unread,
  CAST(COALESCE((SELECT t.lure FROM tel_threads t WHERE t.line_id = sqlc.arg(line) AND t.peer = sqlc.arg(peer)), 0) AS INTEGER) AS lure,
  EXISTS (SELECT 1 FROM tel_threads t JOIN tel_messages m ON m.thread_id = t.id
    WHERE t.line_id = sqlc.arg(line) AND t.peer = sqlc.arg(peer) AND m.blocked_reason = '') AS shown,
  (SELECT COUNT(*) FROM tel_calls c WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer)
    AND c.seen = 0 AND c.direction = 'in' AND c.status IN ('missed', 'voicemail') AND c.wait = '') AS unseen,
  CAST(COALESCE((SELECT c.id FROM tel_calls c WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer) ORDER BY c.at, c.id LIMIT 1), '') AS TEXT) AS first_call;

-- name: ConversationOfMessage :one
SELECT t.line_id, t.peer, CAST(printf('%012d%012d', m.at, m.seq) || m.id AS TEXT) AS place
FROM tel_messages m JOIN tel_threads t ON t.id = m.thread_id WHERE m.id = ?;

-- name: ConversationCounts :one
SELECT
  (SELECT COUNT(*) FROM tel_messages m WHERE m.thread_id = sqlc.arg(thread)) AS messages,
  (SELECT COUNT(*) FROM tel_calls c WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer)) AS calls;

-- name: ConversationBefore :many
SELECT CAST(e.place AS TEXT) AS place FROM (
  SELECT printf('%012d%012d', m.at, m.seq) || m.id AS place FROM tel_messages m WHERE m.thread_id = sqlc.arg(thread)
  UNION ALL
  SELECT printf('%012d%012d', c.at, 0) || c.id AS place FROM tel_calls c WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer)
) e WHERE CAST(sqlc.arg(before) AS TEXT) = '' OR e.place < sqlc.arg(before)
ORDER BY e.place DESC LIMIT sqlc.arg(lim);

-- name: ConversationFrom :many
SELECT CAST(e.place AS TEXT) AS place FROM (
  SELECT printf('%012d%012d', m.at, m.seq) || m.id AS place FROM tel_messages m WHERE m.thread_id = sqlc.arg(thread)
  UNION ALL
  SELECT printf('%012d%012d', c.at, 0) || c.id AS place FROM tel_calls c WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer)
) e WHERE e.place >= CAST(sqlc.arg(first) AS TEXT)
ORDER BY e.place LIMIT sqlc.arg(lim);

-- name: ConversationMessages :many
SELECT * FROM tel_messages WHERE id IN (sqlc.slice(ids));

-- name: ConversationCalls :many
SELECT * FROM tel_calls WHERE id IN (sqlc.slice(ids));

-- name: ConversationSeen :exec
UPDATE tel_calls SET seen = 1 WHERE line_id = ? AND peer = ? AND seen = 0;

-- name: ConversationUnsee :execrows
UPDATE tel_calls SET seen = 0 WHERE tel_calls.id = (
  SELECT c.id FROM tel_calls c WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer)
    AND c.direction = 'in' AND c.status IN ('missed', 'voicemail') AND c.wait = '' ORDER BY c.at DESC, c.id DESC LIMIT 1);

-- name: ConversationDropCalls :many
DELETE FROM tel_calls WHERE line_id = ? AND peer = ? RETURNING id;

-- name: CallsUnseen :one
SELECT COUNT(*) FROM tel_calls WHERE seen = 0 AND direction = 'in' AND status IN ('missed', 'voicemail') AND wait = '';

-- name: TelGoneThread :exec
INSERT INTO tel_gone (line_id, remote_id, at)
SELECT t.line_id, m.remote_id, CAST(sqlc.arg(at) AS INTEGER) FROM tel_messages m JOIN tel_threads t ON t.id = m.thread_id
WHERE t.id = sqlc.arg(thread) AND m.direction = 'in' AND m.remote_id != '' AND m.created_at >= sqlc.arg(since)
ON CONFLICT DO NOTHING;

-- name: TelGoneCalls :exec
INSERT INTO tel_gone (line_id, remote_id, at)
SELECT c.line_id, c.remote_id, CAST(sqlc.arg(at) AS INTEGER) FROM tel_calls c
WHERE c.line_id = sqlc.arg(line) AND c.peer = sqlc.arg(peer) AND c.remote_id != '' AND c.at >= sqlc.arg(since)
ON CONFLICT DO NOTHING;

-- name: TelGoneCall :exec
INSERT INTO tel_gone (line_id, remote_id, at)
SELECT c.line_id, c.remote_id, CAST(sqlc.arg(at) AS INTEGER) FROM tel_calls c WHERE c.id = sqlc.arg(id) AND c.remote_id != ''
ON CONFLICT DO NOTHING;

-- name: TelIsGone :one
SELECT COUNT(*) FROM tel_gone WHERE line_id = ? AND remote_id = ?;

-- name: TelGoneSweep :exec
DELETE FROM tel_gone WHERE at < ?;
