# schedule

Five-field cron expressions with names (`mon`, `jan`) and the macros `@hourly`, `@daily`, `@weekly`, `@monthly` and `@yearly`, for tasks and `TASK.md` files.

- `ParseCron` answers a `Cron` in its one written form (`String`).
- `Next` and `NextN` are the next times in the zone of the time given.
- `Gap` is the shortest time between two runs; what an agent scheduled keeps at least `MinAgentGap` between them.
