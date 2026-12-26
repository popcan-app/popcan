-- name: GetOwner :one
SELECT * FROM owner WHERE id = 1;

-- name: CreateOwner :exec
INSERT INTO owner (id, name, password_hash, webauthn_id, created_at, password_at)
VALUES (1, sqlc.arg(name), sqlc.arg(password_hash), sqlc.arg(webauthn_id), sqlc.arg(created_at), sqlc.arg(created_at));

-- name: SetOwnerPassword :exec
UPDATE owner SET password_hash = ?, password_at = ? WHERE id = 1;

-- name: ListPasskeys :many
SELECT * FROM passkeys ORDER BY created_at, id;

-- name: CreatePasskey :exec
INSERT INTO passkeys (id, name, credential, created_at) VALUES (?, ?, ?, ?);

-- name: UpdatePasskeyCredential :exec
UPDATE passkeys SET credential = ?, last_used_at = ? WHERE id = ?;

-- name: RenamePasskey :execrows
UPDATE passkeys SET name = ? WHERE id = ?;

-- name: DeletePasskey :exec
DELETE FROM passkeys WHERE id = ?;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, created_at, expires_at, user_agent) VALUES (?, ?, ?, ?);

-- name: GetSession :one
SELECT * FROM sessions WHERE token_hash = ?;

-- name: ListSessions :many
SELECT * FROM sessions WHERE expires_at > ? ORDER BY created_at DESC;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = ?;

-- name: DeleteReplacedSession :execrows
DELETE FROM sessions WHERE token_hash = ? AND EXISTS (SELECT 1 FROM server_apps);

-- name: DeleteAllSessions :exec
DELETE FROM sessions;

-- name: DeleteOtherSessions :exec
DELETE FROM sessions WHERE token_hash <> ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= ?;

-- name: CreateSetupToken :exec
INSERT INTO setup_tokens (token_hash, purpose, expires_at) VALUES (?, ?, ?);

-- name: TakeSetupToken :one
UPDATE setup_tokens SET used_at = sqlc.arg(now) WHERE token_hash = sqlc.arg(token_hash) AND purpose = sqlc.arg(purpose) AND used_at = 0 AND expires_at > sqlc.arg(now) RETURNING *;

-- name: PeekSetupToken :one
SELECT * FROM setup_tokens WHERE token_hash = ? AND purpose = ?;

-- name: PruneSetupTokens :exec
DELETE FROM setup_tokens WHERE expires_at < ?;

-- name: CreateAPIToken :exec
INSERT INTO api_tokens (id, name, token_hash, scopes, created_at, expires_at, autonomous, mode) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: KeepTokenWhileUsed :execrows
UPDATE api_tokens SET idle_seconds = expires_at - created_at WHERE id = ? AND mode = 'lite' AND expires_at > created_at AND revoked_at IS NULL;

-- name: GetAPITokenByHash :one
SELECT * FROM api_tokens WHERE token_hash = ? AND revoked_at IS NULL;

-- name: GetAPIToken :one
SELECT * FROM api_tokens WHERE id = ? AND revoked_at IS NULL;

-- name: ListAPITokens :many
SELECT * FROM api_tokens ORDER BY created_at DESC, id;

-- name: SetAPITokenAutonomous :execrows
UPDATE api_tokens SET autonomous = ? WHERE id = ? AND revoked_at IS NULL AND widget IS NULL;

-- name: SetAPITokenMode :execrows
UPDATE api_tokens SET mode = sqlc.arg(mode), idle_seconds = CASE WHEN CAST(sqlc.arg(mode) AS TEXT) = 'lite' THEN idle_seconds ELSE 0 END WHERE id = sqlc.arg(id) AND revoked_at IS NULL AND widget IS NULL;

-- name: SetAPITokenChatRights :execrows
UPDATE api_tokens SET chat_rights = ? WHERE id = ? AND revoked_at IS NULL AND widget IS NULL;

-- name: TouchAPIToken :exec
UPDATE api_tokens SET last_used_at = sqlc.arg(now), expires_at = CASE WHEN idle_seconds > 0 THEN CAST(sqlc.arg(now) AS INTEGER) + idle_seconds ELSE expires_at END WHERE id = sqlc.arg(id);

-- name: RevokeAPIToken :exec
UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL;

-- name: DeleteRecoveryCodes :exec
DELETE FROM recovery_codes;

-- name: AddRecoveryCode :exec
INSERT INTO recovery_codes (code_hash, created_at) VALUES (?, ?);

-- name: CountRecoveryCodes :one
SELECT COUNT(*) FROM recovery_codes;

-- name: TakeRecoveryCode :one
DELETE FROM recovery_codes WHERE code_hash = ? RETURNING code_hash;

-- name: SetAPITokenCards :execrows
UPDATE api_tokens SET cards = ? WHERE id = ? AND revoked_at IS NULL AND widget IS NULL;

-- name: ExtendSession :execrows
UPDATE sessions SET expires_at = ? WHERE token_hash = ? AND expires_at > ?;

-- name: CreateWidgetKey :exec
INSERT INTO api_tokens (id, name, token_hash, scopes, created_at, expires_at, mode, widget) VALUES (?, ?, ?, ?, ?, ?, 'lite', ?);

-- name: WidgetKey :one
SELECT * FROM api_tokens WHERE widget = ? AND revoked_at IS NULL ORDER BY created_at DESC, id LIMIT 1;

-- name: DeleteWidgetKeys :exec
DELETE FROM api_tokens WHERE widget = ? AND id != sqlc.arg(keep);

-- name: UseWidgetKey :exec
UPDATE api_tokens SET last_used_at = ?, expires_at = ? WHERE id = ?;
