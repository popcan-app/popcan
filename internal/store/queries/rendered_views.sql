-- name: ListRenderedViews :many
SELECT * FROM rendered_views ORDER BY skill, name, size;

-- name: ListSkillViews :many
SELECT * FROM rendered_views WHERE skill = ? ORDER BY name, size;

-- name: ItemViews :many
SELECT * FROM rendered_views WHERE kind = ? AND item = ? ORDER BY size;

-- name: ListWidgetTrees :many
SELECT name, item, size, tree, tables FROM rendered_views WHERE kind = 'widget' AND item != '' AND tree != '' ORDER BY item, size;

-- name: PutRenderedView :exec
INSERT INTO rendered_views (skill, name, size, kind, item, tree, tables, data_version, code_version, signals, rendered_at, tried, seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(skill, name, size) DO UPDATE SET kind = excluded.kind, item = excluded.item, tree = excluded.tree, tables = excluded.tables, data_version = excluded.data_version, code_version = excluded.code_version, signals = excluded.signals, rendered_at = excluded.rendered_at, tried = excluded.tried, error = '', error_at = 0;

-- name: PutFailedView :exec
INSERT INTO rendered_views (skill, name, size, kind, item, error, error_at, tried, seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(skill, name, size) DO UPDATE SET error = excluded.error, error_at = excluded.error_at, tried = excluded.tried;

-- name: DropRenderedSize :exec
DELETE FROM rendered_views WHERE skill = ? AND name = ? AND size = ?;

-- name: DeleteRenderedView :exec
DELETE FROM rendered_views WHERE skill = ? AND name = ?;

-- name: RenameRenderedView :exec
UPDATE rendered_views SET name = sqlc.arg(name) WHERE skill = sqlc.arg(skill) AND name = sqlc.arg(was);

-- name: ListViewTables :many
SELECT skill, name, tables FROM rendered_views WHERE kind = 'wallet' AND tables != '' ORDER BY skill, name;

-- name: DeleteSkillViews :exec
DELETE FROM rendered_views WHERE skill = ?;

-- name: RenderedAssetRefs :many
SELECT tree FROM rendered_views WHERE instr(tree, 'asset:') > 0;

-- name: ListPageViews :many
SELECT * FROM rendered_views WHERE kind = 'page' AND size = '' ORDER BY skill, name;

-- name: GetPageView :one
SELECT * FROM rendered_views WHERE kind = 'page' AND skill = ? AND name = ? AND size = ?;

-- name: ListViewSkills :many
SELECT DISTINCT skill FROM rendered_views;

-- name: SeePageVariant :exec
UPDATE rendered_views SET seen_at = sqlc.arg(seen_at) WHERE kind = 'page' AND skill = sqlc.arg(skill) AND name = sqlc.arg(name) AND size = sqlc.arg(size) AND size != '' AND seen_at < sqlc.arg(before);

-- name: SetPageState :exec
UPDATE rendered_views SET state = sqlc.arg(state) WHERE kind = 'page' AND skill = sqlc.arg(skill) AND name = sqlc.arg(name) AND size = sqlc.arg(size);
