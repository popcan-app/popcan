-- name: AddCaptionSeconds :exec
INSERT INTO caption_usage (day, seconds) VALUES (?, ?)
ON CONFLICT (day) DO UPDATE SET seconds = caption_usage.seconds + excluded.seconds;

-- name: GetCaptionSeconds :one
SELECT seconds FROM caption_usage WHERE day = ?;

-- name: PruneCaptionUsage :exec
DELETE FROM caption_usage WHERE day < ?;
