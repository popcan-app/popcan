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
UPDATE widgets SET title = ?, icon = ?, accent = ?, hide_header = ?, flush = ?, mono = ?, face = ?, blocks = ?, updated_at = ? WHERE id = ? AND owner = ?;

-- name: UpdateWidgetBlocks :exec
UPDATE widgets SET face = ?, blocks = ?, updated_at = ? WHERE id = ? AND owner = ?;

-- name: UpdateWidgetLayout :exec
UPDATE widgets SET size = ?, tone = ?, position = ?, hidden = ? WHERE id = ?;

-- name: DeleteWidget :exec
DELETE FROM widgets WHERE id = ?;

-- name: WidgetAssetBlocks :many
SELECT CAST(face || ' ' || blocks AS TEXT) AS refs FROM widgets WHERE instr(face, 'asset:') > 0 OR instr(blocks, 'asset:') > 0;
