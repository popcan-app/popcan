-- name: TelBoxInsert :exec
INSERT INTO tel_boxes (account_id, address, certificate, plain, numbers, sms, confirms, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: TelBoxGet :one
SELECT * FROM tel_boxes WHERE account_id = ?;

-- name: TelBoxesAt :many
SELECT * FROM tel_boxes WHERE address = ? ORDER BY created_at, account_id LIMIT 20;

-- name: TelBoxSetAddress :execrows
UPDATE tel_boxes SET address = ?, certificate = ?, plain = ?, offered = '' WHERE account_id = ?;

-- name: TelBoxSetOffered :execrows
UPDATE tel_boxes SET offered = ? WHERE account_id = ?;

-- name: TelBoxSetRead :execrows
UPDATE tel_boxes SET numbers = ?, sms = ?, confirms = ? WHERE account_id = ?;

-- name: TelBoxSetWay :execrows
UPDATE tel_boxes SET way = ?, code_secret = ? WHERE account_id = ?;

-- name: TelBoxSetFailed :execrows
UPDATE tel_boxes SET failed = ? WHERE address = ?;

-- name: TelBoxPhoneInsert :exec
INSERT INTO tel_box_phones (account_id, number, username, secret_id, created_at) VALUES (?, ?, ?, ?, ?);

-- name: TelBoxPhones :many
SELECT * FROM tel_box_phones WHERE account_id = ? ORDER BY created_at, number LIMIT 10;

-- name: TelBoxPhoneReady :execrows
UPDATE tel_box_phones SET trunk_id = ?, secret_id = '' WHERE account_id = ? AND number = ?;

-- name: TelBoxPhoneDelete :execrows
DELETE FROM tel_box_phones WHERE account_id = ? AND number = ?;

-- name: TelBoxOfTrunk :one
SELECT p.number, b.numbers FROM tel_box_phones p JOIN tel_boxes b ON b.account_id = p.account_id JOIN call_trunks t ON t.account_id = p.trunk_id
WHERE p.trunk_id = CAST(sqlc.arg(trunk) AS TEXT) AND t.host = b.address;

-- name: TelBoxes :many
SELECT b.* FROM tel_boxes b ORDER BY b.created_at, b.account_id LIMIT 20;

-- name: TelBoxPhoneSetSecret :execrows
UPDATE tel_box_phones SET secret_id = ? WHERE account_id = ? AND number = ?;

-- name: TelBoxSetOwn :execrows
UPDATE tel_boxes SET own_uid = ?, way = ?, code_secret = ? WHERE account_id = ?;

-- name: TelBoxUserGet :one
SELECT name FROM tel_box_user WHERE id = 1;

-- name: TelBoxUserKeep :exec
INSERT INTO tel_box_user (id, name) VALUES (1, ?) ON CONFLICT DO NOTHING;
