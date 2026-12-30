-- name: AskInsert :exec
INSERT INTO owner_asks (id, kind, caller, who, chat, run, step, bind, title, body, fields, amount, known, currency, recipient, status, auto, unattended, item, created_at, expires_at, closed_at, send_limit, app, list, follows)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: AskGet :one
SELECT * FROM owner_asks WHERE id = ?;

-- name: AskClose :execrows
UPDATE owner_asks SET status = sqlc.arg(status), answer = sqlc.arg(answer), closed_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: AskFollow :execrows
-- auto is 2 for a request closed by a changed answer: it lets nothing go by itself, so nothing takes it for a yes.
UPDATE owner_asks SET status = sqlc.arg(status), auto = 2, told = MAX(told, CAST(sqlc.arg(told) AS INTEGER)), closed_at = sqlc.arg(now) WHERE id = sqlc.arg(id) AND status = 'pending';

-- name: AskTold :execrows
UPDATE owner_asks SET told = 1 WHERE id = ? AND told = 0;

-- name: AskAdopt :execrows
UPDATE owner_asks SET run = sqlc.arg(run), told = 1 WHERE id = sqlc.arg(id) AND run = sqlc.arg(after) AND status IN ('allowed', 'answered', 'denied');

-- name: AskUse :execrows
UPDATE owner_asks SET used = 1, told = 1 WHERE id = ? AND used = 0 AND status = 'allowed';

-- name: AskSame :one
SELECT * FROM owner_asks
WHERE caller = sqlc.arg(caller) AND run = sqlc.arg(run) AND chat = sqlc.arg(chat) AND bind = sqlc.arg(bind) AND status = 'pending' AND expires_at > sqlc.arg(now)
ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: AskAnsweredIn :one
SELECT * FROM owner_asks
WHERE caller = sqlc.arg(caller) AND run = sqlc.arg(run) AND bind = sqlc.arg(bind) AND auto = 0 AND used = 0 AND status IN ('allowed', 'answered', 'denied') AND closed_at > sqlc.arg(since)
ORDER BY closed_at DESC, id DESC LIMIT 1;

-- name: AskAnsweredInChat :one
SELECT * FROM owner_asks
WHERE caller = sqlc.arg(caller) AND run = '' AND chat = sqlc.arg(chat) AND (chat != '' OR CAST(sqlc.arg(once) AS INTEGER) = 1) AND bind = sqlc.arg(bind) AND auto = 0 AND used = 0 AND status = 'allowed' AND closed_at > sqlc.arg(since)
ORDER BY closed_at DESC, id DESC LIMIT 1;

-- name: AskDeniedSince :one
SELECT * FROM owner_asks
WHERE caller = sqlc.arg(caller) AND bind = sqlc.arg(bind) AND auto = 0 AND status = 'denied' AND closed_at > sqlc.arg(since)
ORDER BY closed_at DESC, id DESC LIMIT 1;

-- name: AskRetireAuto :exec
UPDATE owner_asks SET status = 'expired' WHERE caller = sqlc.arg(caller) AND run = sqlc.arg(run) AND bind = sqlc.arg(bind) AND auto = 1 AND status = 'allowed';

-- name: AskPaidSince :one
SELECT CAST(COALESCE(SUM(amount), 0) AS INTEGER) FROM owner_asks WHERE kind = 'pay' AND auto = 1 AND status = 'allowed' AND currency = ? AND closed_at > ?;

-- name: AskOfRun :many
SELECT * FROM owner_asks WHERE run = ? ORDER BY created_at DESC, id DESC LIMIT 50;

-- name: AskPendingOf :one
SELECT COUNT(*) FROM owner_asks WHERE caller = ? AND list = '' AND status = 'pending' AND expires_at > ?;

-- name: AskPendingOfTask :many
SELECT a.* FROM owner_asks AS a JOIN inbox_items AS i ON i.id = a.item
WHERE i.task_id = sqlc.arg(task) AND a.kind = 'question' AND a.status = 'pending' AND a.run = '' AND a.caller = sqlc.arg(caller) AND a.chat != sqlc.arg(chat)
ORDER BY a.created_at, a.id LIMIT 100;

-- name: AskPendingOutside :one
SELECT COUNT(*) AS every, CAST(COALESCE(SUM(list = sqlc.arg(list)), 0) AS INTEGER) AS own FROM owner_asks WHERE list != '' AND status = 'pending' AND expires_at > sqlc.arg(now);

-- name: AskPendingAll :many
SELECT * FROM owner_asks WHERE status = 'pending' ORDER BY created_at, id LIMIT 1000;

-- name: AskUntoldChats :many
SELECT * FROM owner_asks
WHERE (unattended = 1 OR kind = 'question') AND run = '' AND chat != '' AND told = 0 AND status != 'pending' AND auto != 1
  AND (closed_at > sqlc.arg(since) OR kind = 'question' AND closed_at > sqlc.arg(questions))
ORDER BY closed_at, id LIMIT 100;

-- name: AskWaitingChat :one
SELECT COUNT(*) FROM owner_asks WHERE chat = ? AND run = '' AND unattended = 1 AND status = 'pending' AND expires_at > ?;

-- name: AskPrune :exec
DELETE FROM owner_asks WHERE status != 'pending' AND closed_at < ?;

-- name: AskStanding :one
SELECT * FROM owner_asks
WHERE caller = sqlc.arg(caller) AND run = sqlc.arg(run) AND (run != '' OR chat = sqlc.arg(chat)) AND bind = sqlc.arg(bind) AND auto = 0 AND status IN ('allowed', 'denied') AND closed_at > sqlc.arg(since)
ORDER BY closed_at DESC, id DESC LIMIT 1;

-- name: AskPendingApps :many
SELECT id, item, kind, title, app, who, created_at FROM owner_asks WHERE app != '' AND status = 'pending' AND expires_at > ? ORDER BY created_at, id LIMIT 500;

-- name: AskExtend :execrows
UPDATE owner_asks SET expires_at = sqlc.arg(until) WHERE id = sqlc.arg(id) AND status = 'pending' AND expires_at < sqlc.arg(until);

-- name: AskForget :exec
UPDATE owner_asks SET body = ''
WHERE body != '' AND NOT EXISTS (SELECT 1 FROM inbox_items i WHERE i.id = owner_asks.item AND i.body != '')
  AND (title = CAST(sqlc.arg(title) AS TEXT) OR CAST(sqlc.arg(anyone) AS INTEGER) = 1 AND substr(title, 1, length(CAST(sqlc.arg(title) AS TEXT))) = CAST(sqlc.arg(title) AS TEXT));
