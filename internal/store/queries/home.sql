-- name: HomeLayoutList :many
SELECT * FROM home_layout ORDER BY position, widget_id LIMIT 500;

-- name: HomeLayoutClear :exec
DELETE FROM home_layout;

-- name: HomeLayoutPut :exec
INSERT INTO home_layout (widget_id, position, size, tone, hidden) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (widget_id) DO UPDATE SET position = excluded.position, size = excluded.size, tone = excluded.tone, hidden = excluded.hidden;
