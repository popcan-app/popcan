-- name: InsertSkillApply :exec
INSERT INTO skill_applies (id, slug, actor, caller, kind, status, from_tree, to_tree, reasons, note, created_at, changes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetSkillApply :one
SELECT * FROM skill_applies WHERE id = ?;

-- name: ListSkillApplies :many
SELECT * FROM skill_applies WHERE (CAST(sqlc.arg(slug) AS TEXT) = '' OR slug = sqlc.arg(slug)
    OR instr(changes, '"slug":"' || sqlc.arg(slug) || '"') > 0)
ORDER BY created_at DESC, rowid DESC LIMIT sqlc.arg(lim);

-- name: PendingSkillProposal :one
SELECT * FROM skill_applies WHERE slug = ? AND actor = ? AND to_tree = ? AND kind = 'proposal' AND status = 'pending' LIMIT 1;

-- name: ResolveSkillApply :execrows
UPDATE skill_applies SET status = sqlc.arg(status), resolved_at = sqlc.arg(resolved_at) WHERE id = sqlc.arg(id) AND status = sqlc.arg(was);

-- name: SetSkillApplyChanges :exec
UPDATE skill_applies SET changes = ? WHERE id = ?;

-- name: DeleteSkillApplies :exec
DELETE FROM skill_applies WHERE slug = ?;

-- name: PruneSkillApplies :exec
DELETE FROM skill_applies WHERE id IN (SELECT id FROM skill_applies ORDER BY created_at DESC, rowid DESC LIMIT -1 OFFSET sqlc.arg(keep));

-- name: PendingSkillProposalsOf :many
SELECT * FROM skill_applies WHERE slug = ? AND actor = ? AND kind = 'proposal' AND status = 'pending' ORDER BY created_at, id LIMIT 100;

-- name: OpenSkillApplies :many
SELECT * FROM skill_applies WHERE created_at > sqlc.arg(since) AND (kind = 'self' AND status = 'applied' OR kind = 'proposal' AND status = 'pending') ORDER BY created_at DESC LIMIT 500;
