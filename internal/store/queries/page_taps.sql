-- name: InsertPageTap :execrows
INSERT INTO page_taps (id, skill, page, key, action, sum, status, ref, chat, params, tree, at, query) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (skill, page, key) DO NOTHING;

-- name: GetPageTap :one
SELECT * FROM page_taps WHERE skill = ? AND page = ? AND key = ?;

-- name: GetPageTapByID :one
SELECT * FROM page_taps WHERE id = ?;

-- name: GetPageTapByRun :one
SELECT * FROM page_taps WHERE run_id = ? AND run_id != '';

-- name: WaitingPageTap :one
SELECT * FROM page_taps WHERE status = 'waiting' AND skill = ? AND page = ? AND sum = ? LIMIT 1;

-- name: StartedPageTaps :many
SELECT * FROM page_taps WHERE status = 'started' ORDER BY at, id;

-- name: RecentPageTaps :many
SELECT * FROM page_taps WHERE skill = ? AND page = ? AND query = ? AND at >= ? AND status != 'asked' AND ref != '' ORDER BY at DESC, id DESC LIMIT 200;

-- name: ForgetUnaskedPageTaps :exec
DELETE FROM page_taps WHERE status = 'waiting' AND item = '';

-- name: SetPageTapRun :exec
UPDATE page_taps SET run_id = ? WHERE id = ?;

-- name: SetPageTapItem :exec
UPDATE page_taps SET item = ? WHERE id = ?;

-- name: SetPageTapChat :exec
UPDATE page_taps SET chat = ? WHERE id = ?;

-- name: MovePageTap :execrows
UPDATE page_taps SET status = sqlc.arg(status), params = '' WHERE id = sqlc.arg(id) AND status = sqlc.arg(was);

-- name: DeletePageTap :exec
DELETE FROM page_taps WHERE id = ?;

-- name: DeleteSkillPageTaps :exec
DELETE FROM page_taps WHERE skill = ?;

-- name: PrunePageTaps :exec
DELETE FROM page_taps WHERE status != 'started' AND (page_taps.at < sqlc.arg(before) OR page_taps.id IN (SELECT t.id FROM page_taps t ORDER BY t.at DESC, t.id DESC LIMIT -1 OFFSET sqlc.arg(keep)));
