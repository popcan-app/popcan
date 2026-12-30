-- name: SkillSettingList :many
SELECT * FROM skill_settings WHERE slug = ? ORDER BY name;

-- name: SkillSettingPut :exec
INSERT INTO skill_settings (slug, name, value) VALUES (?, ?, ?)
ON CONFLICT (slug, name) DO UPDATE SET value = excluded.value, gone_at = 0;

-- name: SkillSettingGone :execrows
UPDATE skill_settings SET gone_at = sqlc.arg(now) WHERE slug = sqlc.arg(slug) AND name = sqlc.arg(name) AND gone_at = 0;

-- name: SkillSettingBack :execrows
UPDATE skill_settings SET gone_at = 0 WHERE slug = ? AND name = ?;

-- name: SkillSettingDelete :execrows
DELETE FROM skill_settings WHERE slug = ? AND name = ?;

-- name: SkillSettingsForget :exec
DELETE FROM skill_settings WHERE slug = ?;

-- name: SkillSettingsPrune :execrows
DELETE FROM skill_settings WHERE gone_at > 0 AND gone_at < sqlc.arg(before);
