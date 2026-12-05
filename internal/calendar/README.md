# calendar

Events kept by Popcan, imported from iCalendar files and mirrored from device calendars, merged into one view.

- `Range(from, to)` returns events overlapping the window (at most 400 days) plus occurrences of recurring events expanded with `internal/ical`, ordered by start then id; at most 2000 items and 1000 recurring series per call, with `truncated` set when a cap cut the result. An occurrence's id is `<eventId>@<start>`; `eventId` names the stored event.
- Times are Unix seconds (UTC). Events are validated: a title, end not before start, spans up to 400 days, years 1900 to 2200, supported RRULEs only. At most 50 000 events (`ErrFull`).
- `Import` parses with `internal/ical` (its caps apply) into the calendar named in the request, else the file's `X-WR-CALNAME`, else "Imported"; events upsert by UID (or start and title when there is none). One transaction per import.
- Device sync goes through `Sync` (nil-safe: `ErrUnavailable`, 503), implemented by `devicesync` over the device API. `SyncNow` mirrors each device: events keyed by (device, UID), updated in place, removed when the device no longer has them; device events are read-only here. Each mirrored event keeps the device's name and its local id on the device, a decimal number or nothing. Local and imported events are never touched by a sync. `Run` syncs on a ticker (every 5 minutes in `popcan server`). `FakeSync` serves tests.
- `OpenOnDevice` (`calendar-open`, scope `devices.write`) opens a mirrored event in the device's calendar app through `Opener` (nil-safe: `ErrUnavailable`). An occurrence id opens its series. Only device events with a numeric local id can be opened (`ErrNotOnDevice`, 422); a stopped device answers `ErrAsleep` (409), a device that cannot open it `ErrOpenFailed` (502).
- Calendar colours (`tone`) are derived from the calendar name, so they are stable across calls.
