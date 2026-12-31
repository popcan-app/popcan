# housekeeping

Disk use of the data directory and retention. It owns no data; it prunes what other packages keep, by the `retention.*` settings.

What it removes:

- `runs`: finished task and skill runs queued longer ago than `retention.runDays`. Queued and running runs stay.
- `artifacts`: the steps, logs and result of finished runs past the newest `retention.artifactRuns` runs of each skill. The run rows stay. Files that skills keep between runs (`skill_artifacts`) are capped per skill and not removed here; the `artifacts` part of the usage counts them.
- `temp`: files under `<data>/tmp` and stray `.export-*` files in the data directory older than an hour.
- `audit`: audit rows older than a year (`internal/audit`).
- With every `Tick`: which events and contacts were deleted more than 90 days ago (`internal/changes`).

Guarantees:

- Only regular files are removed; symbolic links are never followed or removed, so nothing outside the data directory is touched. A walk stops after 200,000 entries and reports `incomplete`.
- One clean-up runs at a time; a second gets `ErrBusy` (409). Unknown items are refused before anything is removed.
- `Tick` (in service time, `internal/upkeep`) applies every rule, then, while the disk holding the data directory is fuller than `retention.diskPercent`, asks `OldTraces` for run traces last written more than a day ago, oldest first and only until there is room, and then `PastCalls` for the call recordings past the owner's `calls.*` limits. Recordings within their limits and backups are never removed (DECISIONS 266). `Relieve` (hourly from `internal/app`) does the same, but only while the disk is that full, so a full disk does not wait for the window, or when no `Tick` ran for 24 hours, so a weekly window keeps the `retention.*` days to within a day.
- Sizes of runs and artifacts are the bytes of their stored JSON; the database file shrinks only when SQLite reuses or vacuums the pages.

API: `storage-usage` and `cleanup-plan` (scope `settings.read`), `cleanup-run` (`settings.write`).
