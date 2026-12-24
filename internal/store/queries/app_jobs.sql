-- name: AppJobAdd :execrows
INSERT INTO app_jobs (id, app, kind, source, ref, name, upload, version_code, version_name, sha256, size, signers, permissions, status, auto, kind_by, actor, label, users, held, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: AppJobGet :one
SELECT * FROM app_jobs WHERE id = ?;

-- name: AppJobActive :many
SELECT * FROM app_jobs WHERE finished_at = 0 ORDER BY created_at, id LIMIT 500;

-- name: AppJobCount :one
SELECT COUNT(*) FROM app_jobs WHERE finished_at = 0;

-- name: AppJobLast :many
SELECT * FROM app_jobs WHERE finished_at > 0 ORDER BY finished_at DESC, id DESC LIMIT ?;

-- name: AppJobFailedSince :one
SELECT COUNT(*) FROM app_jobs WHERE app = ? AND version_code = ? AND status IN ('failed', 'cancelled') AND reason != 'night' AND (finished_at > ? OR reason IN ('signature', 'main-only'));

-- name: AppJobState :execrows
UPDATE app_jobs SET status = sqlc.arg(status), reason = sqlc.arg(reason), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND finished_at = 0;

-- name: AppJobBegin :execrows
UPDATE app_jobs SET status = sqlc.arg(status), reason = '', begun = sqlc.arg(begun), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND finished_at = 0;

-- name: AppJobFound :execrows
UPDATE app_jobs SET upload = sqlc.arg(upload), version_code = sqlc.arg(version_code), version_name = sqlc.arg(version_name), sha256 = sqlc.arg(sha256), size = sqlc.arg(size), signers = sqlc.arg(signers), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND finished_at = 0;

-- name: AppJobFinish :execrows
UPDATE app_jobs SET status = sqlc.arg(status), reason = sqlc.arg(reason), updated_at = sqlc.arg(now), finished_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND finished_at = 0;

-- name: AppJobCancel :execrows
UPDATE app_jobs SET status = 'cancelled', updated_at = sqlc.arg(now), finished_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND finished_at = 0 AND status IN ('queued', 'waiting', 'downloading');

-- name: AppJobResume :exec
UPDATE app_jobs SET reason = '', status = 'queued' WHERE finished_at = 0 AND status IN ('downloading', 'installing');

-- name: AppJobsEnd :exec
UPDATE app_jobs SET status = 'cancelled', reason = sqlc.arg(reason), updated_at = sqlc.arg(now), finished_at = sqlc.arg(now) WHERE finished_at = 0;

-- name: AppJobPrune :exec
DELETE FROM app_jobs WHERE finished_at > 0 AND id NOT IN (SELECT id FROM app_jobs WHERE finished_at > 0 ORDER BY finished_at DESC, id DESC LIMIT ?);

-- name: AppJobLanded :execrows
UPDATE app_jobs SET status = 'done', reason = '', updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND status = 'cancelled';

-- name: AppHeldAdd :exec
INSERT INTO app_held (app, created_at) VALUES (?, ?) ON CONFLICT (app) DO NOTHING;

-- name: AppHeldDrop :exec
DELETE FROM app_held WHERE app = ?;

-- name: AppHeldCount :one
SELECT COUNT(*) FROM app_held WHERE app = ?;

-- name: AppJobsAskedSince :one
SELECT COUNT(*) FROM app_jobs WHERE kind IN ('install', 'file') AND held = 1 AND begun != 'over' AND created_at > ?;
