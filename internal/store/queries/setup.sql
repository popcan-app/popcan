-- name: SetupSteps :many
SELECT * FROM setup_steps ORDER BY step LIMIT 16;

-- name: SetSetupStep :exec
INSERT INTO setup_steps (step, answer, done_at) VALUES (?, ?, ?)
ON CONFLICT (step) DO UPDATE SET answer = excluded.answer, done_at = excluded.done_at;
