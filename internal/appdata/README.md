# appdata

Copies of apps' SQLite databases (the Apps data page). A copy is taken from the device's `@popcan.appdata` export and read here, so browsing never touches the app's live files and an asleep device keeps serving its last copy. Everything in the archive and the databases is untrusted (SEC-2): this package is the boundary that parses it.

## Refresh

`Refresh(ctx, device, package, tar)` reads one export (parts `data` and `user_de`) and keeps only SQLite databases:

- A regular file is kept when it starts with `SQLite format 3\0`, whatever its name; a `-wal` sibling is kept when it starts with the WAL magic. `-shm` and `-journal` files are dropped (SQLite rebuilds the shared memory from the WAL; a hot rollback journal is not replayed).
- Names must be `data/…` or `user_de/…` with segments that pass `deviceapi.ValidFileName`; an absolute name, `..`, an empty segment, another part or a control or bidirectional character fails the whole copy with `ErrInvalid`. Symlinks, hard links, devices, FIFOs and duplicate names are skipped and counted, never followed. Files are stored flat as `<n>.db`, so no archive name becomes a path.
- Caps (`Options`): 20000 archive entries and 2 GiB read from the stream (`ErrTooLarge`), 200 databases, 256 MiB per file and 256 MiB per package (later files are skipped and counted), 4 GiB for every copy together (`ErrTooLarge`, the new copy is dropped). A stream that ends without tar's end-of-archive blocks or inside a file fails with `ErrIncomplete`.
- Each kept database is then opened once on its own: a WAL whose frames name a page beyond the file cap is dropped instead of merged; otherwise it is checkpointed into the copy, the copy is switched to rollback journal mode and `user_version` is read. A file SQLite cannot open is dropped and counted. This step has 30 s per database.
- The new copy replaces the old one only when everything above succeeded; a failed refresh keeps the last copy. One refresh per device and package runs at a time (`ErrBusy`).
- Copies live under `$POPCAN_DATA/appdata/<device>/<package>/` with `manifest.json` (copied at, sizes, entries, skipped, databases with their path, size, WAL flag and user version). `Forget` deletes a device's copies; nothing calls it yet when a device is deleted, so those copies stay on disk (unlisted, still counted in the store cap) until removed by hand.
- Every refresh, successful or not, is logged and passed to `Options.Audit` with ids, counts, sizes and milliseconds only; never names of files, SQL or content (SEC-3).

## Reading

`Tables`, `Rows` and `Query` open the copy with `mode=ro&immutable=1`, `query_only` and `trusted_schema=0`, then apply `sqlview` in `ModeRead`: writes, schema changes, `ATTACH`, pragmas and extensions are refused, results are capped (1000 rows, about 4 MiB, 5 s per statement) and blobs carry their first 48 bytes and a sniffed MIME type. At most 8 copies are open at once (`ErrBusy`). `Open` returns the copied file for download. A database path must be one listed in the manifest; anything else is `ErrNotFound`.

Integration: `make it` with `POPCAN_IT_SIDECAR_IMAGE` and `POPCAN_IT_APK` (an APK that keeps an SQLite database) installs the APK on a real device, launches it and takes a copy (`TestITInstallLaunchCopy`).
