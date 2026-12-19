-- name: A11yFixInsert :exec
INSERT INTO a11y_fixes (id, package, kind, target, value, created_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: A11yFixReplace :exec
DELETE FROM a11y_fixes WHERE package = ? AND kind = ? AND target = ?;

-- name: A11yFixesOf :many
SELECT * FROM a11y_fixes WHERE package = ? ORDER BY created_at, id;

-- name: A11yFixesAll :many
SELECT * FROM a11y_fixes ORDER BY package, created_at, id LIMIT ?;

-- name: A11yFixCount :one
SELECT COUNT(*) FROM a11y_fixes;

-- name: A11yFixCountOf :one
SELECT COUNT(*) FROM a11y_fixes WHERE package = ?;

-- name: A11yFixDelete :execrows
DELETE FROM a11y_fixes WHERE id = ?;

-- name: A11yFixDeleteApp :execrows
DELETE FROM a11y_fixes WHERE package = ?;

-- name: A11yGuessPut :exec
INSERT INTO a11y_guesses (package, version, target, label, created_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (package, version, target) DO UPDATE SET label = excluded.label, created_at = excluded.created_at;

-- name: A11yGuessesOf :many
SELECT target, label FROM a11y_guesses WHERE package = ? AND version = ?;

-- name: A11yGuessCount :one
SELECT COUNT(*) FROM a11y_guesses;

-- name: A11yGuessPrune :exec
DELETE FROM a11y_guesses WHERE rowid IN (SELECT rowid FROM a11y_guesses ORDER BY created_at LIMIT ?);

-- name: A11yGuessForget :exec
DELETE FROM a11y_guesses;

-- name: VoicePhraseInsert :exec
INSERT INTO voice_phrases (id, said, means, created_at) VALUES (?, ?, ?, ?);

-- name: VoicePhrases :many
SELECT * FROM voice_phrases ORDER BY created_at, id;

-- name: VoicePhraseCount :one
SELECT COUNT(*) FROM voice_phrases;

-- name: VoicePhraseDelete :execrows
DELETE FROM voice_phrases WHERE id = ?;

-- name: VoicePhrasesForget :exec
DELETE FROM voice_phrases;
