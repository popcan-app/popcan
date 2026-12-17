-- name: ListWidgets :many
SELECT * FROM widgets ORDER BY position, created_at, id;

-- name: ListWidgetsByOwner :many
SELECT * FROM widgets WHERE owner = ? ORDER BY position, created_at, id;

-- name: GetWidget :one
SELECT * FROM widgets WHERE id = ?;

-- name: CountWidgets :one
SELECT count(*) FROM widgets;

-- name: CountWidgetsByOwner :one
SELECT count(*) FROM widgets WHERE owner = ?;

-- name: InsertWidget :exec
INSERT INTO widgets (id, owner, title, icon, accent, hide_header, flush, mono, face, blocks, size, tone, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateWidgetDefinition :exec
UPDATE widgets SET title = ?, icon = ?, accent = ?, hide_header = ?, flush = ?, mono = ?, face = ?, blocks = ?, state = ?, rev = rev + 1, updated_at = ? WHERE id = ? AND owner = ?;

-- name: UpdateWidgetBlocks :exec
UPDATE widgets SET face = ?, blocks = ?, state = ?, rev = rev + 1, updated_at = ? WHERE id = ? AND owner = ?;

-- name: UpdateWidgetState :exec
UPDATE widgets SET state = ?, rev = rev + 1 WHERE id = ?;

-- name: UpdateWidgetLayout :exec
UPDATE widgets SET size = ?, tone = ?, position = ?, hidden = ? WHERE id = ?;

-- name: DeleteWidget :exec
DELETE FROM widgets WHERE id = ?;

-- name: WidgetAssetBlocks :many
SELECT CAST(face || ' ' || blocks AS TEXT) AS refs FROM widgets WHERE instr(face, 'asset:') > 0 OR instr(blocks, 'asset:') > 0;

-- name: InsertWidgetTap :execrows
INSERT INTO widget_taps (id, widget_id, key, sum, status, ref, params, tree, change, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (widget_id, key) DO NOTHING;

-- name: GetWidgetTap :one
SELECT * FROM widget_taps WHERE widget_id = ? AND key = ?;

-- name: GetWidgetTapByID :one
SELECT * FROM widget_taps WHERE id = ?;

-- name: GetWidgetTapByRun :one
SELECT * FROM widget_taps WHERE run_id = ? AND run_id != '';

-- name: WaitingWidgetTap :one
SELECT * FROM widget_taps WHERE status = 'waiting' AND widget_id = ? AND sum = ? LIMIT 1;

-- name: StartedWidgetTaps :many
SELECT * FROM widget_taps WHERE status = 'started' ORDER BY at, id;

-- name: ForgetUnaskedTaps :exec
DELETE FROM widget_taps WHERE status = 'waiting' AND item = '';

-- name: SetWidgetTapRun :exec
UPDATE widget_taps SET run_id = ? WHERE id = ?;

-- name: SetWidgetTapItem :exec
UPDATE widget_taps SET item = ? WHERE id = ?;

-- name: MoveWidgetTap :execrows
UPDATE widget_taps SET status = sqlc.arg(status), params = '' WHERE id = sqlc.arg(id) AND status = sqlc.arg(was);

-- name: DeleteWidgetTap :exec
DELETE FROM widget_taps WHERE id = ?;

-- name: PruneWidgetTaps :exec
DELETE FROM widget_taps WHERE status != 'started' AND (widget_taps.at < sqlc.arg(before) OR widget_taps.id IN (SELECT t.id FROM widget_taps t ORDER BY t.at DESC, t.id DESC LIMIT -1 OFFSET sqlc.arg(keep)));

-- name: SetWidgetView :exec
UPDATE widgets SET sizes = ?, view_error = '' WHERE id = ? AND owner = ?;

-- name: SetWidgetViewError :exec
UPDATE widgets SET view_error = ? WHERE id = ? AND owner = ? AND sizes != '';

-- name: ShowWidgetSize :exec
UPDATE widgets SET face = ?, blocks = ? WHERE id = ?;

-- name: HideWidget :exec
UPDATE widgets SET hidden = 1 WHERE id = ?;
