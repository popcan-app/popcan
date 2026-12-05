# tasks

Scheduled and triggered tasks. A task is either a `script` task (one skill function, `slug#fn`, with fixed params) or an `agent` task (a prompt handed to the built-in agent through the `Agent` interface). Each task has exactly one trigger: a five-field cron expression or one event from the closed list `Events` (`server-started`, `device-started`, `apk-installed`).

## Cron

`ParseCron` is a small parser written here (minute hour day-of-month month day-of-week): `*`, lists, ranges, steps, month and weekday names, `7` as Sunday, and the macros `@hourly`, `@daily`, `@weekly`, `@monthly`, `@yearly`. When both day fields are restricted a day matches either one (the classic rule). Expressions longer than 120 bytes and expressions that can never fire (`0 0 30 2 *`) are rejected. `Next` looks at most five years ahead and is bounded in iterations. `String` returns a normalised form that parses to the same schedule. `FuzzParseCron` checks that the normalised form is stable and that `Next` always moves forward to a whole minute.

## Guarantees

- Times are evaluated in the location passed to `New` and later to `SetLocation` (wiring passes the `server.timeZone` setting, the host's zone when unset); `SetLocation` recomputes the next time of every enabled scheduled task. Stored times are Unix seconds.
- `Tick` runs each due, enabled cron task once and moves `next_at` to the next time after now: missed runs during downtime are not replayed, and turning a task on never back-fills.
- A task never overlaps itself: if a run with its id is queued or running, the new run is recorded as `skipped`. A full run queue also records `skipped`.
- Script tasks run as caller `{kind: task, id}`, so `skills.Authorize` lets them run only approved functions whose approval still matches the skill's tree hash; the owner editing a task never bypasses review. Agent tasks fail with `ErrUnavailable` until `SetAgent` is called.
- `Report` (wired to `runs.OnFinish`) updates the last status only for the task's latest run; a finish that arrives before the launch recorded its run id is held in a bounded map (256).
- At most 500 tasks; names are one cleaned line of 120 runes, prompts 4000 runes, params 16 KiB of valid JSON.
- `Contribute` adds the next five enabled scheduled tasks to the shell's Scheduled activity.

## API

`tasks.read`: `tasks-list`, `tasks-get`, `tasks-cron` (normalised expression and the next five times), `tasks-zone` (the zone schedules run in and its offset now, so the panel previews times in the server's zone, not the browser's). `tasks.write`: `tasks-create`, `tasks-update`, `tasks-enable`, `tasks-delete`. `tasks.run`: `tasks-run`. Runs of a task are listed with `runs-list?task=<id>`.
