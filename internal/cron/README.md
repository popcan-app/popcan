# cron

Parses five-field cron schedules (minute, hour, day of month, month, day of week) with `*`, lists, ranges and steps; Sunday is 0 or 7. When both day fields are restricted a day matches either, as in classic cron.

- `Parse` rejects anything else with `ErrInvalid`, including specs over 200 bytes; it never panics (fuzzed).
- `Next(after)` returns the first matching minute strictly after `after`, in `after`'s location, or the zero time when nothing matches within five years.
- Pure: no clock, no state.
