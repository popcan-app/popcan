-- name: CallTrunkInsert :exec
INSERT INTO call_trunks (account_id, line_id, host, port, transport, srtp, domain, username, auth_user, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: CallTrunkUpdate :execrows
UPDATE call_trunks SET host = ?, port = ?, transport = ?, srtp = ?, domain = ?, username = ?, auth_user = ?, certificate = ? WHERE account_id = ?;

-- name: CallTrunkSetCertificate :execrows
UPDATE call_trunks SET certificate = ? WHERE account_id = ? AND host = ? AND port = ? AND transport = 'tls';

-- name: CallTrunkRenameLine :exec
UPDATE tel_lines SET number = sqlc.arg(number) WHERE account_id = sqlc.arg(account_id) AND number NOT LIKE '+%';

-- name: CallTrunkGet :one
SELECT * FROM call_trunks WHERE account_id = ?;

-- name: CallTrunkList :many
SELECT * FROM call_trunks ORDER BY created_at, account_id LIMIT 32;

-- name: CallTrunkCount :one
SELECT COUNT(*) FROM call_trunks;

-- name: CallTrunksOfAccount :many
SELECT t.account_id FROM call_trunks t JOIN tel_lines l ON l.id = t.line_id
WHERE l.account_id = sqlc.arg(account_id) AND t.account_id != l.account_id ORDER BY t.account_id LIMIT 200;

-- name: CallTrunkByLine :one
SELECT * FROM call_trunks WHERE line_id = ?;

-- name: CallRouteGet :one
SELECT * FROM call_routes WHERE line_id = ?;

-- name: CallRouteUpsert :exec
INSERT INTO call_routes (line_id, voicemail, updated_at) VALUES (?, ?, ?)
ON CONFLICT (line_id) DO UPDATE SET voicemail = excluded.voicemail, updated_at = excluded.updated_at;

-- name: CallLogInsert :exec
INSERT INTO tel_calls (id, line_id, peer, direction, status, duration, at, source, handled_by, blocked_reason, wait)
VALUES (?, ?, ?, ?, ?, 0, ?, 'popcan', ?, ?, ?);

-- name: CallWaitAnswer :execrows
UPDATE tel_calls SET wait_answered = 1 WHERE tel_calls.id = sqlc.arg(id)
  AND (SELECT COUNT(*) FROM tel_calls o WHERE o.line_id = tel_calls.line_id AND o.wait_answered = 1 AND o.at > sqlc.arg(since)) < CAST(sqlc.arg(most) AS INTEGER);

-- name: CallLogFinish :exec
UPDATE tel_calls SET status = sqlc.arg(status), duration = sqlc.arg(duration), handled_by = sqlc.arg(handled_by), reason = sqlc.arg(reason),
  seen = CASE WHEN sqlc.arg(status) = 'missed' AND sqlc.arg(reason) = 'declined' THEN 1 ELSE seen END WHERE id = sqlc.arg(id);

-- name: CallLogSetMedia :execrows
UPDATE tel_calls SET media = ?, media_seconds = ?, media_bytes = ?, media_sides = ?, peaks = ?, side_peaks = ? WHERE id = ?;

-- name: CallLogSetNotice :exec
UPDATE tel_calls SET notice = ?, start_missed = ? WHERE id = ?;

-- name: CallLogSetTask :execrows
UPDATE tel_calls SET task = ?, task_title = ? WHERE id = ? AND wait = ? AND wait != '';

-- name: CallLogGet :one
SELECT * FROM tel_calls WHERE id = ?;

-- name: CallLogPage :many
SELECT * FROM tel_calls
WHERE (CAST(sqlc.arg(before_at) AS INTEGER) = 0 OR at < sqlc.arg(before_at) OR (at = sqlc.arg(before_at) AND id < CAST(sqlc.arg(before_id) AS TEXT)))
  AND (CAST(sqlc.arg(peer) AS TEXT) = '' OR peer = sqlc.arg(peer))
  AND (CAST(sqlc.arg(waited) AS INTEGER) = 1 OR wait = '')
  AND (CAST(sqlc.arg(filter) AS TEXT) = ''
    OR (sqlc.arg(filter) = 'missed' AND direction = 'in' AND status IN ('missed', 'busy', 'failed', 'voicemail'))
    OR (sqlc.arg(filter) = 'blocked' AND blocked_reason != '')
    OR (sqlc.arg(filter) = 'agent' AND handled_by = 'agent')
    OR (sqlc.arg(filter) = 'voicemail' AND media = 'voicemail'))
  AND (CAST(sqlc.arg(needle) AS TEXT) = ''
    OR (CAST(sqlc.arg(digits) AS TEXT) != '' AND instr(peer, sqlc.arg(digits)) > 0)
    OR instr(CAST(sqlc.arg(peers) AS TEXT), char(10) || peer || char(10)) > 0
    OR EXISTS (SELECT 1 FROM call_transcripts t WHERE t.call_id = tel_calls.id AND instr(t.folded, sqlc.arg(needle)) > 0))
ORDER BY at DESC, id DESC LIMIT sqlc.arg(lim);

-- name: CallLogMissedSince :one
SELECT COUNT(*) FROM tel_calls WHERE direction = 'in' AND status IN ('missed', 'voicemail') AND wait = '' AND at >= ?;

-- name: CallLogSetHeard :execrows
UPDATE tel_calls SET heard = CASE WHEN media != '' THEN 1 ELSE heard END, seen = 1 WHERE id = ?;

-- name: CallLogUnheard :one
SELECT COUNT(*) FROM tel_calls WHERE media = 'voicemail' AND heard = 0;

-- name: CallLogDropMedia :exec
UPDATE tel_calls SET media = '', media_seconds = 0, media_bytes = 0, peaks = '', side_peaks = '' WHERE id = ?;

-- name: CallLogMediaOldest :many
SELECT id, media_bytes, at FROM tel_calls WHERE media != '' ORDER BY at, id LIMIT 200;

-- name: CallLogMediaWaited :many
SELECT id FROM tel_calls WHERE media != '' AND wait != '' AND at < ? ORDER BY at, id LIMIT 200;

-- name: CallNoticeChoice :one
SELECT * FROM call_notice_choices ORDER BY id DESC LIMIT 1;

-- name: CallNoticeChoose :exec
INSERT INTO call_notice_choices (scope, version, at) VALUES (?, ?, ?);

-- name: CallNoticePhrase :one
SELECT sound FROM call_notice_phrase WHERE id = 1;

-- name: CallNoticePhrasePut :exec
INSERT INTO call_notice_phrase (id, sound, at) VALUES (1, ?, ?) ON CONFLICT (id) DO UPDATE SET sound = excluded.sound, at = excluded.at;

-- name: CallNoticePhraseDelete :exec
DELETE FROM call_notice_phrase;

-- name: CallLogMediaBytes :one
SELECT CAST(COALESCE(SUM(media_bytes), 0) AS INTEGER) FROM tel_calls WHERE media != '';

-- name: CallLogDelete :execrows
DELETE FROM tel_calls WHERE id = ?;

-- name: CallLineHasTrunk :one
SELECT COUNT(*) FROM call_trunks WHERE line_id = ?;

-- name: CallDialRemember :execrows
INSERT INTO call_dials (key, at) VALUES (?, ?) ON CONFLICT (key) DO NOTHING;

-- name: CallDialKnown :one
SELECT at FROM call_dials WHERE key = ?;

-- name: CallDialForget :exec
DELETE FROM call_dials WHERE key = ?;

-- name: CallDialPrune :exec
DELETE FROM call_dials WHERE at < ?;
