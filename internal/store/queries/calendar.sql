-- name: EventInsert :exec
INSERT INTO calendar_events (id, calendar, title, location, note, starts_at, ends_at, all_day, rrule, zone, uid, source, device, created_at, updated_at, over_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: EventUpdate :exec
UPDATE calendar_events SET calendar = ?, title = ?, location = ?, note = ?, starts_at = ?, ends_at = ?, all_day = ?, rrule = ?, zone = ?, updated_at = ?, over_at = ?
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
SELECT * FROM calendar_events
WHERE rrule != '' AND starts_at < sqlc.arg(until) AND (over_at = 0 OR over_at > sqlc.arg(since))
ORDER BY starts_at, id LIMIT sqlc.arg(lim);

-- name: EventAll :many
SELECT * FROM calendar_events ORDER BY starts_at, id LIMIT ?;

-- name: EventCount :one
SELECT COUNT(*) FROM calendar_events;

-- name: EventCalendars :many
SELECT calendar, source, device, CAST(MAX(device_name) AS TEXT) AS device_name, COUNT(*) AS n FROM calendar_events GROUP BY calendar, source, device ORDER BY calendar, source, device;

-- name: EventsOfDevice :many
SELECT * FROM calendar_events WHERE source = 'device' AND device = ? ORDER BY id;

-- name: EventSetDeviceRef :exec
UPDATE calendar_events SET local_id = ?, phone_calendar = ?, free = ?, skips = ? WHERE id = ?;

-- name: EventsDropPhoneCalendar :exec
DELETE FROM calendar_events WHERE source = 'device' AND phone_calendar = ?;

-- name: PhoneCalendars :many
SELECT * FROM phone_calendars ORDER BY account, name, key;

-- name: PhoneCalendarPut :exec
INSERT INTO phone_calendars (key, name, account, gap, left_out) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (key) DO UPDATE SET name = excluded.name, account = excluded.account, gap = excluded.gap, left_out = excluded.left_out;

-- name: PhoneCalendarDelete :exec
DELETE FROM phone_calendars WHERE key = ?;
