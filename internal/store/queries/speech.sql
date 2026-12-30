-- name: SpeechProgram :one
SELECT * FROM speech_program WHERE id = 1;

-- name: UseSpeechProgram :exec
UPDATE speech_program SET image = ?, list = ? WHERE id = 1;

-- name: KnowSpeechProgram :exec
UPDATE speech_program SET newest_version = ?, newest_image = ?, checked_at = ? WHERE id = 1;

-- name: SpeechLanguages :many
SELECT * FROM speech_languages ORDER BY added_at, rowid;

-- name: PutSpeechLanguage :exec
INSERT INTO speech_languages (code, understood, voice, added_at) VALUES (?, ?, ?, ?)
ON CONFLICT (code) DO UPDATE SET understood = excluded.understood, voice = excluded.voice;

-- name: DropSpeechLanguage :exec
DELETE FROM speech_languages WHERE code = ?;

-- name: SpeechTerms :many
SELECT sha256 FROM speech_terms;

-- name: AcceptSpeechTerms :exec
INSERT INTO speech_terms (sha256, accepted_at) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: SpeechJobs :many
SELECT * FROM speech_jobs ORDER BY created_at, rowid;

-- name: PutSpeechJob :exec
INSERT INTO speech_jobs (id, job, choices, open, created_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET job = excluded.job, open = excluded.open;

-- name: PruneSpeechJobs :exec
DELETE FROM speech_jobs WHERE open = 0 AND id NOT IN (SELECT id FROM speech_jobs ORDER BY created_at DESC, rowid DESC LIMIT 20);
