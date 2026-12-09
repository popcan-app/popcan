-- name: InsertRepair :exec
INSERT INTO repairs (id, skill, ref, signature, tree, run, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: FinishRepair :exec
UPDATE repairs SET status = ?, chat = ?, fixed_tree = ?, resumed = ?, finished_at = ? WHERE id = ?;

-- name: RepairsSince :many
SELECT * FROM repairs WHERE skill = ? AND created_at >= ? ORDER BY created_at DESC LIMIT 50;

-- name: PruneRepairs :exec
DELETE FROM repairs WHERE created_at < ?;

-- name: FailInterruptedRepairs :exec
UPDATE repairs SET status = 'unfixed', finished_at = ? WHERE status = 'running';
