-- name: CodeInsert :execrows
INSERT INTO codes (id, code, source, ref, sender, app, device_id, device, at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: CodeListStored :many
SELECT * FROM codes WHERE expires_at > ? ORDER BY at DESC, id DESC LIMIT ?;

-- name: CodePrune :exec
DELETE FROM codes WHERE expires_at < ?;

-- name: CodeCount :one
SELECT COUNT(*) FROM codes;

-- name: CodeMailRecent :many
SELECT m.id, m.code, m.from_name, m.from_addr, m.account_id, m.created_at
FROM mail_messages m
WHERE m.code != '' AND m.junk = 0 AND m.created_at > ?
ORDER BY m.created_at DESC, m.id DESC LIMIT ?;

-- name: CodeSMSRecent :many
SELECT m.id, m.code, t.peer, l.number, m.created_at
FROM tel_messages m
JOIN tel_threads t ON t.id = m.thread_id
JOIN tel_lines l ON l.id = t.line_id
WHERE m.code != '' AND m.direction = 'in' AND m.blocked_reason != 'blocked' AND m.created_at > ?
ORDER BY m.created_at DESC, m.seq DESC LIMIT ?;
