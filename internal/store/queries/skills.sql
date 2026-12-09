-- name: ListSkills :many
SELECT * FROM skills ORDER BY slug;

-- name: GetSkill :one
SELECT * FROM skills WHERE slug = ?;

-- name: PutSkill :exec
INSERT INTO skills (slug, tree_hash, commit_hash, meta, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(slug) DO UPDATE SET tree_hash = excluded.tree_hash, commit_hash = excluded.commit_hash, meta = excluded.meta, updated_at = excluded.updated_at;

-- name: DeleteSkill :exec
DELETE FROM skills WHERE slug = ?;

-- name: ListSkillFunctions :many
SELECT * FROM skill_functions WHERE slug = ? ORDER BY name;

-- name: ListAllSkillFunctions :many
SELECT * FROM skill_functions ORDER BY slug, name;

-- name: GetSkillFunction :one
SELECT * FROM skill_functions WHERE slug = ? AND name = ?;

-- name: DeleteSkillFunctions :exec
DELETE FROM skill_functions WHERE slug = ?;

-- name: InsertSkillFunction :exec
INSERT INTO skill_functions (slug, name, spec) VALUES (?, ?, ?);

-- name: ListSkillApprovals :many
SELECT * FROM skill_approvals WHERE slug = ? ORDER BY name;

-- name: GetSkillApproval :one
SELECT * FROM skill_approvals WHERE slug = ? AND name = ?;

-- name: PutSkillApproval :exec
INSERT INTO skill_approvals (slug, name, tree_hash, needs, hosts, approved_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(slug, name) DO UPDATE SET tree_hash = excluded.tree_hash, needs = excluded.needs, hosts = excluded.hosts, approved_at = excluded.approved_at;

-- name: DeleteSkillApproval :exec
DELETE FROM skill_approvals WHERE slug = ? AND name = ?;

-- name: DeleteSkillApprovals :exec
DELETE FROM skill_approvals WHERE slug = ?;

-- name: GetSkillTests :one
SELECT * FROM skill_tests WHERE slug = ?;

-- name: PutSkillTests :exec
INSERT INTO skill_tests (slug, tree_hash, results, error, ran_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(slug) DO UPDATE SET tree_hash = excluded.tree_hash, results = excluded.results, error = excluded.error, ran_at = excluded.ran_at;

-- name: DeleteSkillTests :exec
DELETE FROM skill_tests WHERE slug = ?;
