-- name: ListSkillApps :many
SELECT * FROM skill_apps ORDER BY slug;

-- name: GetSkillApp :one
SELECT * FROM skill_apps WHERE slug = ?;

-- name: SkillAppByPackage :one
SELECT * FROM skill_apps WHERE package = ?;

-- name: BindSkillApp :exec
INSERT INTO skill_apps (slug, package, changed_at) VALUES (?, ?, ?)
ON CONFLICT(slug) DO UPDATE SET package = excluded.package,
  signers = CASE WHEN skill_apps.package = excluded.package THEN skill_apps.signers ELSE '[]' END,
  state = CASE WHEN skill_apps.package = excluded.package THEN skill_apps.state ELSE 'active' END;

-- name: DeleteSkillApp :exec
DELETE FROM skill_apps WHERE slug = ?;

-- name: SetSkillAppState :exec
UPDATE skill_apps SET state = ?, signers = ?, changed_at = ? WHERE slug = ?;

-- name: PutDevicePackage :exec
INSERT INTO device_packages (device, package, signers, enabled, seen_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(device, package) DO UPDATE SET signers = excluded.signers, enabled = excluded.enabled, seen_at = excluded.seen_at;

-- name: PruneDevicePackages :exec
DELETE FROM device_packages WHERE device = ? AND seen_at < ?;

-- name: DeleteDevicePackages :exec
DELETE FROM device_packages WHERE device = ?;

-- name: DeleteDevicePackage :exec
DELETE FROM device_packages WHERE device = ? AND package = ?;

-- name: GetDevicePackage :one
SELECT signers, enabled, seen_at FROM device_packages WHERE device = ? AND package = ?;

-- name: HasDevicePackages :one
SELECT EXISTS (SELECT 1 FROM device_packages WHERE device = ?);

-- name: PackageInstalls :many
SELECT p.device, p.signers, p.enabled, d.name FROM device_packages p JOIN devices d ON d.id = p.device
WHERE p.package = ? ORDER BY d.name, p.device;

-- name: DevicePresence :many
SELECT d.id, d.name, EXISTS (SELECT 1 FROM device_packages p WHERE p.device = d.id) AS listed,
  EXISTS (SELECT 1 FROM device_packages p WHERE p.device = d.id AND p.package = sqlc.arg(package)) AS installed
FROM devices d ORDER BY d.name, d.id;

-- name: ListSkillRenames :many
SELECT * FROM skill_renames ORDER BY old;

-- name: SetSkillRenameState :exec
UPDATE skill_renames SET state = ? WHERE old = ?;

-- name: RetreeSkillApproval :exec
UPDATE skill_approvals SET tree_hash = sqlc.arg(new_tree) WHERE slug = sqlc.arg(slug) AND name = sqlc.arg(name) AND tree_hash = sqlc.arg(old_tree);

-- name: SkillOldNames :many
SELECT old FROM skill_renames WHERE new = ? ORDER BY old;

-- name: RetreeSkillApplies :exec
UPDATE skill_applies SET to_tree = sqlc.arg(new_tree) WHERE slug = sqlc.arg(slug) AND to_tree = sqlc.arg(old_tree);
