# backup

Backups of one Popcan server: a gzip tar in `$POPCAN_DATA/backups/<id>.tar.gz` (mode 0600) holding

- `popcan.db`: a consistent copy of the database made with `VACUUM INTO` while the server runs;
- `stash.key`: the Stash key, when it exists, so a restore can open the Stash again;
- `skills/...`: the skills repository directory (`$POPCAN_DATA/skills`, `.git` included), regular files only, symlinks skipped;
- `manifest.json`: format 1, id, time, version, parts and the device snapshots taken through `Devices`.

Guarantees:

- One backup or restore at a time (`ErrBusy`). A backup that fails leaves no archive, a `failed` row with a short code (`failed`, `too-large`) and calls the `OnFailure` hook. Rows still `running` at start are marked `interrupted`.
- Archives are capped (`DefaultLimits`: 50 000 entries, 64 GiB).
- `Tick` runs a scheduled backup when the cron schedule (`backups.schedule`) has a due minute after the last scheduled backup (or after the service started), then prunes. A schedule that does not parse turns scheduled backups off. `Prune` keeps the newest `keep` finished backups and drops failed rows after 30 days; dropping a backup also asks `Devices` to drop its snapshots.
- Lists are newest first with keyset paging.
- Restore is two-step. `Restore` checks and unpacks the archive into `$POPCAN_DATA/restore/` and writes `restore/PENDING`; `ApplyPending`, called by `popcan server` before the database opens, moves the current database, key and skills into `restore.previous/` and the staged ones into place. `CancelRestore` drops the staging. Device snapshots are restored through `Devices` when it is wired; otherwise the result says `devicesSkipped`.
- `Extract` treats the archive as untrusted: only the names above, no links, no absolute or `..` paths, no duplicates, caps on entries and bytes, the database must start with the SQLite header; fuzzed by `FuzzExtract`.
- API: listing, status and creating need `backups.read`/`backups.write`; deleting, cancelling a restore, downloading and restoring are owner-only, and downloading and restoring also need a recent sign-in (`428` otherwise), because the archive holds the Stash key.

`Devices` (nil-safe; nil means no device snapshots) is wired by the coordinator to the device platform; `FakeDevices` serves tests.

- Times in the API are Unix seconds.
