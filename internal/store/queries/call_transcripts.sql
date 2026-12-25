-- name: TranscriptAsk :exec
INSERT INTO call_transcripts (call_id, state, asked_at, updated_at) VALUES (sqlc.arg(call_id), 'waiting', sqlc.arg(at), sqlc.arg(at))
ON CONFLICT (call_id) DO UPDATE SET state = 'waiting', problem = '', tries = 0, next_at = 0, told = 0, asked_at = excluded.asked_at, updated_at = excluded.updated_at;

-- name: TranscriptClear :exec
UPDATE call_transcripts SET planned = 0, text = '', folded = '' WHERE call_id = ?;

-- name: TranscriptPartsClear :exec
DELETE FROM call_transcript_parts WHERE call_id = ?;

-- name: TranscriptPartsReopen :exec
UPDATE call_transcript_parts SET state = '' WHERE call_id = ? AND state = 'missing';

-- name: TranscriptGet :one
SELECT * FROM call_transcripts WHERE call_id = ?;

-- name: TranscriptNext :one
SELECT * FROM call_transcripts WHERE state = 'waiting' AND next_at <= ? ORDER BY asked_at, call_id LIMIT 1;

-- name: TranscriptPlanned :execrows
UPDATE call_transcripts SET planned = 1, updated_at = ? WHERE call_id = ? AND state = 'waiting';

-- name: TranscriptPartInsert :exec
INSERT INTO call_transcript_parts (call_id, idx, side, from_ms, to_ms) VALUES (?, ?, ?, ?, ?);

-- name: TranscriptParts :many
SELECT * FROM call_transcript_parts WHERE call_id = ? ORDER BY idx LIMIT 2000;

-- name: TranscriptPartSet :execrows
UPDATE call_transcript_parts SET state = ?, text = ? WHERE call_id = ? AND idx = ? AND state = '';

-- name: TranscriptProgress :exec
UPDATE call_transcripts SET tries = 0, problem = '', updated_at = ? WHERE call_id = ? AND state = 'waiting';

-- name: TranscriptTouch :execrows
UPDATE call_transcripts SET updated_at = ? WHERE call_id = ? AND state = 'waiting';

-- name: TranscriptLater :exec
UPDATE call_transcripts SET problem = ?, tries = ?, next_at = ?, updated_at = ? WHERE call_id = ? AND state = 'waiting';

-- name: TranscriptEnd :execrows
UPDATE call_transcripts SET state = ?, told = 0, problem = ?, text = ?, folded = ?, updated_at = ? WHERE call_id = ? AND state = 'waiting';

-- name: TranscriptStopAll :execrows
UPDATE call_transcripts SET state = 'failed', problem = 'off', updated_at = ? WHERE state = 'waiting';

-- name: TranscriptHurry :exec
UPDATE call_transcripts SET next_at = 0 WHERE state = 'waiting' AND problem IN ('unset', 'consent', 'key', 'budget');

-- name: TranscriptUntold :many
SELECT t.call_id, c.line_id, c.media, c.wait FROM call_transcripts t JOIN tel_calls c ON c.id = t.call_id
WHERE t.state = 'done' AND t.told = 0 ORDER BY t.asked_at LIMIT 50;

-- name: TranscriptTold :exec
UPDATE call_transcripts SET told = 1 WHERE call_id = ?;

-- name: TranscriptDelete :exec
DELETE FROM call_transcripts WHERE call_id = ?;

-- name: TranscriptBriefs :many
SELECT call_id, state, problem, CAST(length(text) AS INTEGER) AS size,
  CAST(substr(text, max(1, instr(folded, CAST(sqlc.arg(needle) AS TEXT)) - 80), 400) AS TEXT) AS excerpt,
  CAST(max(0, instr(folded, CAST(sqlc.arg(needle) AS TEXT)) - 81) AS INTEGER) AS skipped
FROM call_transcripts WHERE call_id IN (sqlc.slice(ids));
