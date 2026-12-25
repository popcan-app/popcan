# ical

Reads and writes iCalendar files (RFC 5545) for calendar imports and device calendar sync; an untrusted input boundary.

- `Parse` keeps VEVENTs with UID, SUMMARY, LOCATION, DESCRIPTION, DTSTART, DTEND or DURATION and RRULE, plus the calendar's `X-WR-CALNAME`. Times become UTC, with the zone of the start kept in `Zone`: `Z` times as given, `TZID` times through the injected `Zones` lookup (unknown zones and floating times count as UTC), `VALUE=DATE` as all-day. A missing end becomes start + DURATION, one day for all-day events, or the start itself; spans are capped at 400 days. Events without a start are skipped; a missing title becomes "Event". Text is cleaned with `textcap`.
- Caps: 4 MiB, 5000 events, 100 properties per event, nesting depth 8; past one the whole input fails with `ErrTooLarge`; no event fails with `ErrEmpty`. Never panics (fuzzed); `Encode` output parses again.
- Recurrence: `ParseRule` supports FREQ=DAILY|WEEKLY|MONTHLY|YEARLY with INTERVAL, COUNT, UNTIL, WKST, BYDAY (weekly, or the Nth weekday of a month, also from its end and as BYSETPOS), BYMONTHDAY and BYMONTH (yearly); anything else is `ErrRule` and the event is kept without recurrence. `Occurrences` expands a rule into starts overlapping a window, in order and at the same time of day in the zone of its start, at most `limit`, walking at most 200 000 steps. Monthly rules skip months without the start's day, as RFC 5545 says.
- `Ends` says by when a rule is over: a moment soon after its last date or, with a count, after as many periods as that takes. It does not walk the series, and cannot tell for one that skips months or years without its day (the 31st, a fifth Monday). `ParseDates` reads the dates Android keeps out of a series.
- `Calendar.Maker` replaces the PRODID that `Encode` writes, for files strangers get.
- `Encode` writes what RFC 5545 requires: `DTSTAMP` from `Event.Changed`, no `DTEND` for an event without a length, a repeating event in its zone with a `VTIMEZONE` of the clock's changes for 20 years after the last start, and `UNTIL` in the form of the start.
- Pure: no clock, no file access; the zone lookup is injected.
