# devicesync

`calendar.Sync` and `calendar.Opener` over the single-phone `fleet.Manager` (`Get`, `Do`) and the device API (`calendar.accounts`, `calendar.events`, `display.launch`; `device/docs/PROTOCOL.md`, "Calendars of all accounts"). A read-only mirror: nothing is pushed to the phone. It never decodes device output itself: `internal/deviceapi` caps and validates it, `internal/calendar` cleans what it stores.

- `Read` needs a phone that is running and connected (`calendar.ErrAsleep` otherwise) and reports the feature `calendarAccounts` (`calendar.ErrOldPhone`). It lists the calendars of every account and reads each one that is not left out in pages of 500, by the ids of its events. More than 200 calendars or 50 000 events are `calendar.ErrFull`; the pass is bounded by 2 minutes (`DeviceWait`).
- A calendar the phone answers with an error, or with something Popcan cannot read in full, is `calendar.GapUnread` and the others are still read. One that disappears meanwhile is skipped. One whose account keeps its events off the phone is `calendar.GapOff`.
- The key of a calendar is a hash of its id, account and name, since Android gives the id of a deleted calendar to a new one.
- Each event is keyed by its provider row id (`l:<localId>`), which is also kept to open it. Cancelled events are skipped. A recurring event's end is its start plus its RFC 5545 `duration`, or Android's `P3600S`; one without a readable end is marked `NoEnd`.
- Only the primary user's calendars are read, not those inside clone profiles.
- `Open` checks that the phone is running and connected (`calendar.ErrAsleep` otherwise) and sends `display.launch` on display 0 with `content://com.android.calendar/events/<localId>`, built by `deviceapi.OpenCalendarEvent` from a numeric id only. `not_found` becomes `calendar.ErrNoApp`, any other error `calendar.ErrOpenFailed`.
