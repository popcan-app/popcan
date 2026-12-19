# upkeep

Service time: the owner's window for heavy work (DECISIONS 179). `Window` is a span that repeats every day or every week; `Service` runs a list of jobs once in each window, one after another, and when the owner asks.

## Guarantees

- `Parse` reads a window from its settings (`daily` or `weekly`, a day `sun`…`sat`, a start `HH:MM`, 1 to 6 hours; the setting offers 1, 2, 3, 4 and 6) and refuses anything else with `ErrWindow`. `Next(now)` is the window holding `now`, or the first one after it, in `now`'s zone; a window may cross midnight. `Holds(now)` says whether one holds it.
- `Run` sleeps until the next window, at most 10 minutes at a time and until `Changed` (settings), then runs one pass: the jobs in the order they were added. When `Options.Ready` says that what the jobs need is not up yet (the phone is still starting), a scheduled pass waits for it, looking every 30 seconds, at most 15 minutes, then runs anyway. A window in which a scheduled pass already started is not served again, also after a restart in the middle of the pass: the passes are kept in `Options.File` (JSON, at most 64 KiB read, the last 5 passes of at most 32 jobs), written when a pass starts and after each job. Trimming to 5 keeps the newest scheduled pass, so passes the owner starts never make a served window look unserved. A pass cut off by a restart is read back as ended at its last job.
- A job gets a context that ends with the window (by the wall clock) and is not started when less than its `Room` is left of it (`late`). `Beyond(ctx)` is the same context without the window's end, for work that must not be cut off once begun; it still ends with the server. `ByOwner(ctx)` says whether the pass was started by the owner. Its entry has a status (`done`, `nothing`, `skipped`, `failed`, `late`), a count whose meaning is the job's, and a code, never an error's text (SEC-3): `timeout` when the error is a deadline, else the job's code or `error`.
- `RunNow` starts a pass at once that lasts as long as the window would. While a pass runs, or one is already asked for, it answers `ErrBusy` (409).
- `Open` is true inside the window and while any pass runs; what installs updates by itself asks it. `Hold` pauses automations until its release is called (each release counts once); `Holding` says whether any hold is on. A job holds only for the part that restarts something.
- The clock is injected (`Clock`: `Now` and `After`); `internal/app` passes the wall clock, tests a fake one.

API: `upkeep-status` (scope `settings.read`), `upkeep-run` (`settings.write`).

## Where the jobs come from

`internal/app/upkeep.go` adds them: `apps` (F-Droid sources and Google Play are asked, automatic updates are started at once and the job waits while one is queued or being done; its count is the updates found), `dexopt` (`packages.dexopt` when the phone has the feature), `cleanup` (`housekeeping.Tick` and the asset sweep), `blocklists` (`blocklist.Fetcher.Refresh` of the enabled lists) and `phoneImage` (pull, and only when the image differs: hold automations and installs, wait until nobody uses the phone (no viewer, lease, install, running skill run or live agent chat) or else skip with `busy` when the window ends, then back up and `fleet.UpdateImage` on `Beyond`, so the end of the window never rolls a good update back; the old image is removed, DECISIONS 178). `Ready` is the phone answering its device API, or nobody wanting it on.
