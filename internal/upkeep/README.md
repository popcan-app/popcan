# upkeep

Service time: the owner's window for heavy work (DECISIONS 179). `Window` is a span that repeats every day or every week; `Service` runs a list of jobs once in each window, one after another, and when the owner asks.

## Guarantees

- `Parse` reads a window from its settings (`daily` or `weekly`, a day `sun`…`sat`, a start `HH:MM`, 1 to 12 hours) and refuses anything else with `ErrWindow`. `Next(now)` is the window holding `now`, or the first one after it, in `now`'s zone; a window may cross midnight. `Holds(now)` says whether one holds it.
- `Run` sleeps until the next window, at most 10 minutes at a time and until `Changed` (settings), then runs one pass: the jobs in the order they were added. A window in which a scheduled pass already started is not served again, also after a restart, since the passes are kept in `Options.File` (JSON, at most 64 KiB read, the last 5 passes of at most 32 jobs).
- A job gets a context that ends with the window (by the wall clock) and is not started when less than its `Room` is left of it (`late`). Its entry has a status (`done`, `nothing`, `skipped`, `failed`, `late`), a count whose meaning is the job's, and a code, never an error's text (SEC-3): `timeout` when the error is a deadline, else the job's code or `error`.
- `RunNow` starts a pass at once that lasts as long as the window would. While a pass runs, or one is already asked for, it answers `ErrBusy` (409).
- `Open` is true inside the window and while any pass runs; what installs updates by itself asks it. `Hold` pauses automations until its release is called (each release counts once); `Holding` says whether any hold is on. A job holds only for the part that restarts something.
- The clock is injected (`Clock`: `Now` and `After`); tests run on a fake one.

API: `upkeep-status` (scope `settings.read`), `upkeep-run` (`settings.write`).

## Where the jobs come from

`internal/app/upkeep.go` adds them: `apps` (F-Droid sources and Google Play are asked, automatic updates install, the job waits while one is being done), `dexopt` (`packages.dexopt` when the phone has the feature), `cleanup` (`housekeeping.Tick` and the asset sweep), `blocklists` (`blocklist.Fetcher.Refresh` of the enabled lists) and `phoneImage` (pull, and only when the image differs: hold, back up, `fleet.UpdateImage`, which removes the old image, DECISIONS 178).
