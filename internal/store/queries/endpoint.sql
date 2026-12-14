-- name: GetEndpoint :one
SELECT seed FROM endpoint WHERE id = 1;

-- name: PutEndpoint :exec
INSERT INTO endpoint (id, seed, created_at) VALUES (1, ?, ?) ON CONFLICT (id) DO NOTHING;
