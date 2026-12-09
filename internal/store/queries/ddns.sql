-- name: DDNSNames :many
SELECT * FROM ddns_names WHERE dns_key = ? ORDER BY name LIMIT 4;

-- name: DDNSNameAdd :exec
INSERT INTO ddns_names (name, dns_key, generated, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (name) DO UPDATE SET dns_key = excluded.dns_key, generated = excluded.generated, seq = CASE WHEN ddns_names.dns_key = excluded.dns_key THEN ddns_names.seq ELSE 0 END, updated_at = excluded.updated_at;

-- name: DDNSNameSent :exec
UPDATE ddns_names SET seq = ?, sent_mode = ?, sent_at = ?, updated_at = ? WHERE name = ?;

-- name: DDNSNameSeq :exec
UPDATE ddns_names SET seq = ? WHERE name = ?;

-- name: DDNSNameStatus :exec
UPDATE ddns_names SET revision = ?, status = ?, updated_at = ? WHERE name = ? AND revision < ?;

-- name: DDNSNameDelete :exec
DELETE FROM ddns_names WHERE name = ?;

-- name: DDNSOtherKeysDelete :exec
DELETE FROM ddns_names WHERE dns_key != ?;

-- name: DDNSNamesClear :exec
DELETE FROM ddns_names;

-- name: DDNSEvents :one
SELECT * FROM ddns_events WHERE id = 1;

-- name: DDNSError :exec
INSERT INTO ddns_events (id, last_error, error_at) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET last_error = excluded.last_error, error_at = excluded.error_at;

-- name: DDNSCertTried :exec
INSERT INTO ddns_events (id, cert_error, cert_tried_at) VALUES (1, ?, ?)
ON CONFLICT (id) DO UPDATE SET cert_error = excluded.cert_error, cert_tried_at = excluded.cert_tried_at;
