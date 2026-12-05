-- name: GetAgentDataPolicy :one
SELECT * FROM agentdata_policies WHERE owner = ?;

-- name: PutAgentDataPolicy :exec
INSERT INTO agentdata_policies (owner, owner_writes, owner_schema, others_read, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(owner) DO UPDATE SET owner_writes = excluded.owner_writes, owner_schema = excluded.owner_schema, others_read = excluded.others_read, updated_at = excluded.updated_at;

-- name: DeleteAgentDataPolicy :exec
DELETE FROM agentdata_policies WHERE owner = ?;
