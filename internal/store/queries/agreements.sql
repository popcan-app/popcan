-- name: AgreementAcceptances :many
SELECT * FROM agreement_acceptances ORDER BY service, version DESC LIMIT 256;

-- name: AgreementAccept :exec
INSERT INTO agreement_acceptances (service, version, text, accepted_at, audit_id) VALUES (?, ?, ?, ?, ?);

-- name: AgreementChoices :many
SELECT * FROM agreement_choices ORDER BY service LIMIT 16;

-- name: AgreementChoose :exec
INSERT INTO agreement_choices (service, wanted, chosen_at) VALUES (?, ?, ?)
ON CONFLICT (service) DO UPDATE SET wanted = excluded.wanted, chosen_at = excluded.chosen_at;

-- name: AddAuditID :one
INSERT INTO audit (at, actor, action, target, detail) VALUES (?, ?, ?, ?, ?) RETURNING id;
