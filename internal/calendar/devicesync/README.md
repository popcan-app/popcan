# devicesync

`calendar.Sync` and `calendar.Opener` over the device API (`calendar.calendars`, `calendar.list`, `display.launch`; device `docs/PROTOCOL.md`, "Contacts and calendar sync"). A read-only mirror: nothing is pushed to devices. It never decodes device output itself: `internal/deviceapi` caps and validates it, `internal/calendar` cleans what it stores.

- Devices take part when they are running, connected and report feature `calendar`. A device that is stopped or fails is left out of the pass, so its mirrored events stay as they were.
- `Pull` reads each device's calendars, then `calendar.list` in pages of 500 until the device's `total` is reached, a page is empty, or `50000 / 500 + 2` rounds have run, so a device that always claims more cannot hold the pass. Events are grouped by calendar name (unknown or unnamed calendars become "Device"), sorted by name; a device without calendars still reports one empty calendar, so events it deleted are removed.
- Each event is keyed by its provider row id (`l:<localId>`), which is also kept to open it. Cancelled events, events without a body and events whose local id is not a number are skipped. A recurring event's end is its start plus its RFC 5545 `duration`.
- `Open` checks that the device is running and connected (`calendar.ErrAsleep` otherwise) and sends `display.launch` on display 0 with `content://com.android.calendar/events/<localId>`, built by `deviceapi.OpenCalendarEvent` from a numeric id only. Any device error becomes `calendar.ErrOpenFailed`.
