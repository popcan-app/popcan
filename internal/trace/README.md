# trace

The journal of a work: records in the `trace_records` table of the main database, blobs (screens, bodies) in `<data>/traces/<work>/`. A trace is data, not a log: logs, metrics and errors carry only work ids, counts and timings.

Guarantees:

- Only work ids (`wk_…`) name a trace, so a path never leaves the traces directory.
- A record's data is JSON up to 16 KiB; larger data is stored as `{"dropped":true}`. A trace holds at most 8 MiB: a blob that would pass that is not kept and its record says so (`blob: false`).
- `Prune` deletes traces whose last record is older than the keep time (setting `traces.keepDays`, default 7) and then the oldest traces while all of them take more than `traces.maxMiB` (default 512). The server prunes every hour.
- `Shed` deletes traces last written before a given time, oldest first and only until its caller has enough room; `internal/housekeeping` asks for it when the disk is full.
- The owner reads and deletes any trace (`traces-list`, `traces-get`, `traces-blob`, `traces-delete`); tokens get 403. Blobs are served as attachments with `nosniff`.

Records written today: `lease` (queued, granted, requeued, lost, ended, atomic), `action` (the device operation, device, display and apps, never typed text), `flow` (metadata of a traffic flow of an app the work held; for a decrypted flow also its endpoint and sketches of the request, 600 bytes, and response, 1200 bytes, credentials redacted), `signal` (matched and claimed, `<code N>` instead of a code) and the skills records `step`, `checkpoint`, `effect`, `failure` and `tape`. The panel's run trace (DECISIONS 91) reads them through `traces-get`.

`Store.Hide` is applied to every record and blob before it is written (DECISIONS 138).
