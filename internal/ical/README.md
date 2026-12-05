# ical

Reads and writes iCalendar files (RFC 5545) for calendar imports and device calendar sync; an untrusted input boundary.

- `Parse` keeps VEVENTs with UID, SUMMARY, LOCATION, DESCRIPTION, DTSTART, DTEND or DURATION and RRULE, plus the calendar's `X-WR-CALNAME`. Times become UTC: `Z` times as given, `TZID` times through the injected `Zones` lookup (unknown zones and floating times count as UTC), `VALUE=DATE` as all-day. A missing end becomes start + DURATION, one day for all-day events, or the start itself; spans are capped at 400 days. Events without a start are skipped; a missing title becomes "Event". Text is cleaned with `textcap`.
- Caps: 4 MiB, 5000 events, 100 properties per event, nesting depth 8; past one the whole input fails with `ErrTooLarge`; no event fails with `ErrEmpty`. Never panics (fuzzed); `Encode` output parses again.
- Recurrence: `ParseRule` supports FREQ=DAILY|WEEKLY|MONTHLY|YEARLY with INTERVAL, COUNT, UNTIL and BYDAY (weekly only); anything else is `ErrRule` and the event is kept without recurrence. `Occurrences` expands a rule into starts overlapping a window, in order, at most `limit`, walking at most 200 000 steps. Monthly rules skip months without the start's day, as RFC 5545 says.
- Pure: no clock, no file access; the zone lookup is injected.
