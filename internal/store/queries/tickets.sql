-- name: TicketBoxGet :one
SELECT * FROM ticket_box WHERE slot = 1;

-- name: TicketBoxPut :exec
INSERT INTO ticket_box (slot, pop_id, revision, expires_at, found, read_at, good_at, wanted_at, waited, hello_at, hello_tries,
  receipt_at, receipt_tries, letters_hold, box_hold, clock_wrong, stopped)
VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (slot) DO UPDATE SET pop_id = excluded.pop_id, revision = excluded.revision, expires_at = excluded.expires_at,
  found = excluded.found, read_at = excluded.read_at, good_at = excluded.good_at, wanted_at = excluded.wanted_at,
  waited = excluded.waited, hello_at = excluded.hello_at, hello_tries = excluded.hello_tries, receipt_at = excluded.receipt_at,
  receipt_tries = excluded.receipt_tries, letters_hold = excluded.letters_hold, box_hold = excluded.box_hold,
  clock_wrong = excluded.clock_wrong, stopped = excluded.stopped;

-- name: TicketThreadList :many
SELECT * FROM ticket_threads ORDER BY ticket;

-- name: TicketThreadGet :one
SELECT * FROM ticket_threads WHERE ticket = ?;

-- name: TicketThreadPut :exec
INSERT INTO ticket_threads (ticket, ours, topic, state, closed_by, closed_at, reopen_until, said, read_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (ticket) DO UPDATE SET ours = excluded.ours, topic = excluded.topic, state = excluded.state, closed_by = excluded.closed_by,
  closed_at = excluded.closed_at, reopen_until = excluded.reopen_until, said = excluded.said, read_at = excluded.read_at;

-- name: TicketLetterAdd :exec
INSERT INTO ticket_letters (id, ticket, kind, topic, text, about, at) VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: TicketLetterList :many
SELECT * FROM ticket_letters ORDER BY at, rowid;

-- name: TicketLetterOf :many
SELECT * FROM ticket_letters WHERE ticket = ? ORDER BY at, rowid;

-- name: TicketLetterSince :many
SELECT id, ticket, kind, at, sent_at, tries, listed, why FROM ticket_letters WHERE at >= ? ORDER BY at DESC, rowid DESC;

-- name: TicketLetterGet :one
SELECT * FROM ticket_letters WHERE id = ?;

-- name: TicketLetterSent :exec
UPDATE ticket_letters SET at = ?, sent_at = ?, tries = ? WHERE id = ?;

-- name: TicketLetterMark :exec
UPDATE ticket_letters SET listed = ?, why = ?, tries = ? WHERE id = ?;

-- name: TicketLetterErase :exec
DELETE FROM ticket_letters WHERE ticket = ? AND kind <> 'delete';

-- name: TicketMessageAdd :execrows
INSERT INTO ticket_messages (id, ticket, text, at, new) VALUES (?, ?, ?, ?, ?) ON CONFLICT (id) DO NOTHING;

-- name: TicketMessageMark :exec
UPDATE ticket_messages SET new = ? WHERE id = ?;

-- name: TicketMessageList :many
SELECT id, ticket, at, new, seen FROM ticket_messages ORDER BY at, rowid;

-- name: TicketMessageOf :many
SELECT * FROM ticket_messages WHERE ticket = ? ORDER BY at, rowid;

-- name: TicketMessageNew :many
SELECT id FROM ticket_messages WHERE new = 1 ORDER BY at, rowid LIMIT ?;

-- name: TicketMessageUnseen :one
SELECT count(*) FROM ticket_messages WHERE seen = 0;

-- name: TicketMessageSeen :exec
UPDATE ticket_messages SET seen = 1 WHERE ticket = ? AND seen = 0;

-- name: TicketMessageErase :exec
DELETE FROM ticket_messages WHERE ticket = ?;

-- name: TicketDraftGet :one
SELECT * FROM ticket_draft WHERE slot = 1;

-- name: TicketDraftPut :exec
INSERT INTO ticket_draft (slot, topic, text, about, articles) VALUES (1, ?, ?, ?, ?)
ON CONFLICT (slot) DO UPDATE SET topic = excluded.topic, text = excluded.text, about = excluded.about, articles = excluded.articles;

-- name: TicketDraftClear :exec
DELETE FROM ticket_draft;

-- name: TicketThreadsClear :exec
DELETE FROM ticket_threads;

-- name: TicketLettersClear :exec
DELETE FROM ticket_letters;

-- name: TicketMessagesClear :exec
DELETE FROM ticket_messages;
