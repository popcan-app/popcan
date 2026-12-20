# sources

Runs the sources of widget modules on their schedule and keeps what they answer for the views (DECISIONS 210). A source is a function of a module with a source spec (`skills.SourceResult`, `scripthost.SourceSpec`); each run is a normal run of `internal/runs`, so it takes one place of the host's limit of jobs (`internal/capacity`) and its device lease like any other.

- `Tick` (every 20 s in the app, like tasks) starts the approved sources of active modules that are due, at most `MaxPerTick` (8) a pass, the earliest first, and none whose run is still queued or running. A source never run, or whose module changed since its last try, is due at once; then at its regular time, `schedule.Every.Next` of its `every` with the phase of its ref and the server's seed (DECISIONS 197). Nothing starts while the server holds scheduled work (`Deps.Held`, a service pass). A full queue tries again after `Busy` (1 minute), never later than the regular time. Rows of sources the code no longer has are dropped.
- `Keep` (called by `internal/skills` after a run of a source): the data with the time and the tree it came from, or the error (Stash values masked, at most 400 characters), its class and the count of tries in a row. A transient failure is tried again after `Deps.Retry` (`repair.RetryDelay`: 2 minutes, 10, 30, 2 hours, then 6 hours, each within 20%), unless the source says `retry: "none"`, and never later than its regular time; other failures wait for it. What the source answered before stays. Then the module's views are touched.
- `Frame` is what `useSource` reads: `{data, updatedAt (milliseconds), stale, error}` per source; stale when the last try failed or the data is older than two periods. `Version` names the rows, and `internal/views` adds it to a view's data version.
- `List` is the state of a module's sources; `Forget` drops them with the module.
- Table `module_sources` (migration 00319): one row per source, keyed by skill and source.

Not here: a failure of a source never starts a repair (the caller `source` is not one `internal/repair` handles), and offline mode does not pause sources yet.
