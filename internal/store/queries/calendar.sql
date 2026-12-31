-- name: EventInsert :exec
INSERT INTO calendar_events (id, calendar, title, location, note, starts_at, ends_at, all_day, rrule, zone, uid, source, device, created_at, updated_at, over_at, free, skips, listed, odd, etag)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: EventUpdate :exec
UPDATE calendar_events SET calendar = ?, title = ?, location = ?, note = ?, starts_at = ?, ends_at = ?, all_day = ?, rrule = ?, zone = ?, updated_at = ?, over_at = ?, free = ?, skips = ?, listed = ?, odd = ?, etag = ?
WHERE id = ?;

-- name: EventGet :one
SELECT * FROM calendar_events WHERE id = ?;

-- name: EventByUID :one
SELECT * FROM calendar_events WHERE source = ? AND device = ? AND uid = ?;

-- name: EventDelete :exec
DELETE FROM calendar_events WHERE id = ?;

-- name: EventRange :many
SELECT * FROM calendar_events
WHERE rrule = '' AND listed = 0 AND starts_at < sqlc.arg(until) AND ends_at > sqlc.arg(since)
ORDER BY starts_at, id
LIMIT sqlc.arg(lim);

-- name: EventRecurring :many
SELECT * FROM calendar_events
WHERE rrule != '' AND starts_at < sqlc.arg(until) AND (over_at = 0 OR over_at > sqlc.arg(since))
ORDER BY starts_at, id LIMIT sqlc.arg(lim);

-- name: EventIDs :many
SELECT id FROM calendar_events ORDER BY starts_at, id LIMIT ?;

-- name: EventObject :one
SELECT raw FROM calendar_objects WHERE event_id = ?;

-- name: EventObjectPut :exec
INSERT INTO calendar_objects (event_id, raw) VALUES (?, ?) ON CONFLICT (event_id) DO UPDATE SET raw = excluded.raw;

-- name: EventObjectBytes :one
SELECT CAST(COALESCE(SUM(length(raw)), 0) AS INTEGER) FROM calendar_objects;

-- name: EventTimesClear :execrows
DELETE FROM calendar_times WHERE event_id = ?;

-- name: EventTimeAdd :exec
INSERT INTO calendar_times (event_id, at, title, location, note, starts_at, ends_at, all_day, free, changed) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: EventTimeGet :one
SELECT * FROM calendar_times WHERE event_id = ? AND at = ?;

-- name: EventTimesCount :one
SELECT COUNT(*) FROM calendar_times;

-- name: EventTimesRange :many
SELECT sqlc.embed(calendar_events), sqlc.embed(calendar_times) FROM calendar_times
JOIN calendar_events ON calendar_events.id = calendar_times.event_id
WHERE calendar_times.starts_at < sqlc.arg(until) AND calendar_times.ends_at > sqlc.arg(since)
ORDER BY calendar_times.starts_at, calendar_times.event_id
LIMIT sqlc.arg(lim);

-- name: EventCount :one
SELECT COUNT(*) FROM calendar_events;

-- name: EventCalendars :many
SELECT calendar, source, device, CAST(MAX(device_name) AS TEXT) AS device_name, COUNT(*) AS n FROM calendar_events GROUP BY calendar, source, device ORDER BY calendar, source, device;

-- name: EventsOfDevice :many
SELECT * FROM calendar_events WHERE source = 'device' AND device = ? ORDER BY id;

-- name: EventSetDeviceRef :exec
UPDATE calendar_events SET local_id = ?, phone_calendar = ? WHERE id = ?;

-- name: EventsDropPhoneCalendar :exec
DELETE FROM calendar_events WHERE source = 'device' AND phone_calendar = ?;

-- name: PhoneCalendars :many
SELECT * FROM phone_calendars ORDER BY account, name, key;

-- name: PhoneCalendarPut :exec
INSERT INTO phone_calendars (key, name, account, gap, left_out) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (key) DO UPDATE SET name = excluded.name, account = excluded.account, gap = excluded.gap, left_out = excluded.left_out;

-- name: PhoneCalendarDelete :exec
DELETE FROM phone_calendars WHERE key = ?;
