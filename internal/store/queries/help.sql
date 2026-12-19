-- name: SaveHelpLink :exec
INSERT INTO help_links (id, mode, display, created_at, expires_at, opened_at, token_hash, helper_hash, state, ended, inputs)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
  opened_at = excluded.opened_at,
  token_hash = excluded.token_hash,
  helper_hash = excluded.helper_hash,
  state = excluded.state,
  ended = excluded.ended,
  inputs = max(help_links.inputs, excluded.inputs)
WHERE help_links.state != 'ended';

-- name: SetHelpLinkInputs :exec
UPDATE help_links SET inputs = max(inputs, CAST(sqlc.arg(inputs) AS INTEGER)) WHERE id = sqlc.arg(id);

-- name: ListHelpLinks :many
SELECT * FROM help_links ORDER BY created_at DESC, id DESC LIMIT 11;

-- name: PruneHelpLinks :exec
DELETE FROM help_links WHERE id NOT IN (SELECT id FROM help_links ORDER BY created_at DESC, id DESC LIMIT 11);
