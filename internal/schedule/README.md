# schedule

Five-field cron expressions with names (`mon`, `jan`) and the macros `@hourly`, `@daily`, `@weekly`, `@monthly` and `@yearly`, for tasks and `TASK.md` files.

- `ParseCron` answers a `Cron` in its one written form (`String`).
- `Next` and `NextN` are the next times in the zone of the time given.
- `Gap` is the shortest time between two runs; what an agent scheduled keeps at least `MinAgentGap` between them.

## Every (DECISIONS 197)

`ParseEvery` reads a period with a phase of its own: `10m`, `15m`, `30m`, `hourly`, `2h`, `6h`, `daily` or `weekly` (also `1h`, `60m`, `24h`, `1d`, `7d`); `daily` and `weekly` may add `around HH:MM` (`weekly around mon 07:00`, Monday when no day is given) or `window service`. `String` is its one written form, at most `MaxEveryLen` bytes.

- The phase comes from `Hash(seed, ref)`, FNV-64a of the server's seed and the job's ref, never from a random source: the same server and job always get the same times, across restarts.
- `Spread(period)` is `min(period/6, 30m)`. Periods under a day run at `floor((now - phase)/period)*period + period + phase` in the zone's wall clock, with the phase in `[0, spread)`: 100 hourly jobs land in the first 10 minutes of the hour, no minute holding more than twice the mean. A plain `daily` or `weekly` spreads its phase over the whole period instead (DECISIONS 198): a time of day from the hash, and for `weekly` a weekday from it too, so jobs written without a time never crowd one hour. `around` places the phase in `[-spread, +spread)` around its time; `weekly around` without a day uses Monday.
- `window service` runs in the service window a `Window` answers (`internal/upkeep`), at most `min(spread, window/2)` after its start; `weekly` picks a weekday from the hash among daily windows. A `daily` job among weekly windows runs each day at the window's time of day, inside the window on its day, so it still runs daily. Without a window it falls back to midnight plus the phase.
- `Next(after, …)` is the first time strictly after `after`: runs missed while the server was down collapse into one.
- `Gap` is the period. `MinAgentGap` holds for prompts and for what agents schedule, `MinSourceGap` (10 minutes) for widget sources.
