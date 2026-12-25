-- name: EventInsert :exec
INSERT INTO calendar_events (id, calendar, title, location, note, starts_at, ends_at, all_day, rrule, zone, uid, source, device, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: EventUpdate :exec
UPDATE calendar_events SET calendar = ?, title = ?, location = ?, note = ?, starts_at = ?, ends_at = ?, all_day = ?, rrule = ?, zone = ?, updated_at = ?
WHERE id = ?;

-- name: EventGet :one
SELECT * FROM calendar_events WHERE id = ?;

-- name: EventByUID :one
SELECT * FROM calendar_events WHERE source = ? AND device = ? AND uid = ?;

-- name: EventDelete :exec
DELETE FROM calendar_events WHERE id = ?;

-- name: EventRange :many
SELECT * FROM calendar_events
WHERE rrule = '' AND starts_at < sqlc.arg(until) AND ends_at > sqlc.arg(since)
ORDER BY starts_at, id
LIMIT sqlc.arg(lim);

-- name: EventRecurring :many
SELECT * FROM calendar_events WHERE rrule != '' AND starts_at < sqlc.arg(until) ORDER BY starts_at, id LIMIT sqlc.arg(lim);

-- name: EventAll :many
SELECT * FROM calendar_events ORDER BY starts_at, id LIMIT ?;

-- name: EventCount :one
SELECT COUNT(*) FROM calendar_events;

-- name: EventCalendars :many
SELECT calendar, source, device, CAST(MAX(device_name) AS TEXT) AS device_name, COUNT(*) AS n FROM calendar_events GROUP BY calendar, source, device ORDER BY calendar, source, device;

-- name: EventsOfDevice :many
SELECT * FROM calendar_events WHERE source = 'device' AND device = ? ORDER BY id;

-- name: EventSetDeviceRef :exec
UPDATE calendar_events SET device_name = ?, local_id = ? WHERE id = ?;
