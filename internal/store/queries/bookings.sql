-- name: AddBooking :exec
INSERT INTO calendar_bookings (id, owner, title, name, note, zone, starts_at, ends_at, gap, all_day_free, status, key_hash, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetBooking :one
SELECT * FROM calendar_bookings WHERE id = ?;

-- name: BookingAtKey :one
SELECT * FROM calendar_bookings WHERE key_hash = ?;

-- name: BookingsWaiting :many
SELECT * FROM calendar_bookings WHERE status = 'requested' AND expires_at > sqlc.arg(now) ORDER BY starts_at, id;

-- name: CountBookingsMade :one
SELECT COUNT(*) FROM calendar_bookings WHERE owner = ? AND created_at > sqlc.arg(since);

-- name: BookedStarts :many
SELECT e.starts_at FROM calendar_bookings b JOIN calendar_events e ON e.id = b.event_id
WHERE b.owner = ? AND b.status = 'booked' AND e.starts_at >= sqlc.arg(since) AND e.starts_at < sqlc.arg(until) ORDER BY e.starts_at;

-- name: SetBookingItem :exec
UPDATE calendar_bookings SET item_id = ? WHERE id = ?;

-- name: AskBookingAgain :execrows
UPDATE calendar_bookings SET asked_again = 1 WHERE id = ? AND status = 'requested' AND asked_again = 0;

-- name: SettleBooking :execrows
UPDATE calendar_bookings SET status = sqlc.arg(status), event_id = sqlc.arg(event_id)
WHERE id = sqlc.arg(id) AND status = sqlc.arg(was);

-- name: DropOldBookings :exec
DELETE FROM calendar_bookings WHERE ends_at < sqlc.arg(before);
