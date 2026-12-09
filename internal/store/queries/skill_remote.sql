-- name: GetSkillRemote :one
SELECT * FROM skill_remote WHERE id = 1;

-- name: PutSkillRemote :exec
INSERT INTO skill_remote (id, url, branch, secret_id, public_key, host_key, last_pushed, last_pushed_at, last_error, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET url = excluded.url, branch = excluded.branch, secret_id = excluded.secret_id,
  public_key = excluded.public_key, host_key = excluded.host_key, last_pushed = excluded.last_pushed,
  last_pushed_at = excluded.last_pushed_at, last_error = excluded.last_error, updated_at = excluded.updated_at;

-- name: SetSkillRemotePushed :exec
UPDATE skill_remote SET host_key = ?, last_pushed = ?, last_pushed_at = ?, last_error = '' WHERE id = 1;

-- name: SetSkillRemoteError :exec
UPDATE skill_remote SET last_error = ? WHERE id = 1;

-- name: DeleteSkillRemote :exec
DELETE FROM skill_remote WHERE id = 1;
