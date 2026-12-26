-- name: VersionGet :one
SELECT * FROM versions WHERE part = ?;

-- name: VersionPut :exec
INSERT INTO versions (part, version, since) VALUES (?, ?, ?)
ON CONFLICT (part) DO UPDATE SET version = excluded.version, since = excluded.since;

-- name: AddressCheckPut :exec
INSERT OR REPLACE INTO address_checks (kind, address, at, problems, host, proxy) VALUES (?, ?, ?, ?, ?, ?);

-- name: AddressChecksTidy :exec
DELETE FROM address_checks WHERE kind LIKE 'app:%' AND substr(kind, 5) NOT IN (SELECT id FROM server_apps WHERE state <> 'removed');

-- name: AddressCheckGet :one
SELECT * FROM address_checks WHERE kind = ?;

-- name: UnfinishedRuns :many
SELECT id FROM runs WHERE status IN ('queued', 'running') ORDER BY queued_at DESC, id DESC LIMIT ?;

-- name: UnfinishedChats :many
SELECT id FROM agent_chats WHERE status = 'running' ORDER BY updated_at DESC, id DESC LIMIT ?;

-- name: AddressBeforeGet :one
SELECT origin FROM address_before WHERE id = 1;

-- name: AddressBeforePut :exec
INSERT OR REPLACE INTO address_before (id, origin) VALUES (1, ?);

-- name: AddressBeforeDrop :exec
DELETE FROM address_before;
