-- name: ListSkillArtifacts :many
SELECT slug, name, kind, size_bytes, description, run_id, saved_at, seq, caller_id FROM skill_artifacts WHERE slug = ? ORDER BY name;

-- name: GetSkillArtifact :one
SELECT * FROM skill_artifacts WHERE slug = ? AND name = ?;

-- name: PutSkillArtifact :exec
INSERT INTO skill_artifacts (slug, name, kind, content, size_bytes, description, run_id, saved_at, seq, caller_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(slug, name) DO UPDATE SET kind = excluded.kind, content = excluded.content, size_bytes = excluded.size_bytes,
  description = excluded.description, run_id = excluded.run_id, saved_at = excluded.saved_at, seq = excluded.seq, caller_id = excluded.caller_id;

-- name: DeleteSkillArtifact :execrows
DELETE FROM skill_artifacts WHERE slug = ? AND name = ?;

-- name: DeleteSkillArtifacts :exec
DELETE FROM skill_artifacts WHERE slug = ?;

-- name: ForgetSkillArtifacts :execrows
DELETE FROM skill_artifacts;

-- name: SkillArtifactBytes :one
SELECT CAST(COALESCE(SUM(size_bytes), 0) AS INTEGER) FROM skill_artifacts;
