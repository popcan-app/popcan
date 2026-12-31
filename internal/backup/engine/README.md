# engine

The contract of the program that keeps backups, restic. It knows areas, snapshots and keys, and nothing of what is backed up or when. [internal/backup](../README.md) uses it. The suite and a fake in memory are in [enginetest](../enginetest/README.md).

| Seam     | Who implements it                                     | Who calls it               |
| -------- | ----------------------------------------------------- | -------------------------- |
| `Engine` | a package that writes and reads restic's words        | the service of backups     |
| `Runner` | a local process for tests, a container for the server | the engine                 |
| `Place`  | the kinds of places                                   | the service, for an `Area` |

An area is `Area{Name, Reach, Key, Hint}`: the service asks a `Place` for the `Reach` and adds the key. Everything here is data and checks; nothing opens a file or a connection.

## What an Engine holds to

- Every call checks its arguments first (`Check`, `CheckPair`) and answers `ErrInvalid` before anything starts. `said` may be nil and is never called after the call returned.
- Errors are those of `errors.go`, found with `errors.Is`. The program's own words never become part of an error; they may go to the log without secrets. An unknown exit code is an error, `ErrFailed` when nothing says more.
- Ids are whole (`CheckIDs`): the beginning of one, or a word like `latest`, is `ErrInvalid`. A tag has no comma (`CheckTags`).
- A context that ends gives an error that is both `ErrInterrupted` and the cause of the context. The engine sets its own limit on silence and answers `ErrPlaceGone` for an area with an address, else `ErrInterrupted`.
- After `ErrInterrupted` the area is as good as before for older snapshots. A lock may stay: only the caller knows whether another run is alive, so only it calls `Unlock`. Every call can be repeated, except an `Init` that was cut: where it left a key and no area it answers `ErrBegun` from then on, and the folder has to be emptied by whoever knows that nothing else is in it. Removing a key or a snapshot that is gone, or copying one that is there, is no error.
- `Size` answers what the area takes where it lies, also behind an address, by asking the program and not the place.
- `List`, `Keys`, `Read`, `Size`, `Check` and `Restore` take no lock and work beside one, and so does `Copy` in the area it reads from: a server that was lost while it deleted keeps nobody from its backups. Whoever removes from an area waits by itself until nobody here reads it. `RemoveKey`, `Forget`, `Prune` and `Repair` need the area alone, the others share it.
- `Backup` answers `ErrPartly` together with the snapshot. For every other error there is none. A dump that fails leaves none (`ErrSource`).
- `Restore` puts the content of the folder directly into the target, verifies it, keeps holes as holes, overwrites what is there and leaves other files alone.
- `Read` stops at its limit with `ErrTooLarge` and does not hold more than that in memory.
- `Check` answers its `Report` together with `ErrDamaged`. After `Repair`, a `Backup` with `Anew` brings back the data that is still in the source, for older snapshots too; another `Check` names what stays broken.
- `RemoveKey` of the key in use is `ErrRefused`. All keys of an area are equal: whoever has one can remove the others.
- `Copy` gives a snapshot a new id and keeps its time and tags. `Copy`, and `Init` with `like`, take at most one area with an address, because the program takes the secrets of one place.
- What a snapshot says about itself (time, tags, sizes) is written by whoever made it.

To see whether a place can be written, read and cleaned: `Init` (or `Keys` when `ErrExists`), `AddKey` with a random secret, `RemoveKey` of it. `ErrRefused` for the last alone is a place that keeps everything.

## What a Runner holds to

- `Command.Check` first, `ErrInvalid` when it fails. It adds the program, its temporary folder, its cache and its limits itself; a command never names those. Without `Dir` a run starts in an empty temporary folder it can write to: a repair leaves files there.
- A `Word` is its text and then the path of the mount or file it names, as the run sees it. Files are readable by the run alone, outlive it never, and appear in no argument, variable, label or log.
- `Folder` of a mount is a path as the server sees it; a container form turns it into the host's. A mount without `Write` is read-only.
- A run with a volume keeps owners and attributes, so it has the rights for that; every other run has none. Files a run leaves in the area belong to the server afterwards.
- Without `Ends` there is no network. With them the run reaches these and nothing else: the container form sets `HTTPS_PROXY` and `HTTP_PROXY` to a proxy that takes `CONNECT` and plain requests for exactly the hosts and ports of `Ends`, and the server opens the connections under `dialguard.Network`. A local form sets neither and the run connects by itself.
- When no connection to an end comes about for a minute while the run asks for one, the run is ended with `ErrPlaceGone`; the program alone would try for 15.
- When the context ends, or `Out` or `Err` answers an error: TERM, after 10 seconds KILL. `Run` returns only when nothing of the run is alive, with that cause. Both writers get bytes as they come, never at the same time.
- Runs left over from an earlier server are removed by a method of the container form, `Sweep`, which the server calls before it touches any folder of a run.

## Memory of a run

`MemoryMost` (1280 MiB) is where the kernel ends a run of restic, and from `MemorySoft` (1024 MiB) on it slows the run down until what it wrote is on the disk. Measured with restic 0.20.0 on amd64 (2026-12-31), its own memory without the cache of files:

| Small files | Backup         | Restore        |
| ----------- | -------------- | -------------- |
| 300000      | 217 MiB        | 293 MiB        |
| 600000      | 284 MiB        | 596 MiB        |
| 1000000     | 294 to 308 MiB | 760 to 860 MiB |
| 1300000     | 316 MiB        | 916 MiB        |

- **The soft limit has to lie above what restic holds itself.** Below it nothing can be taken back, and the restore crawls instead of ending. A million files came back in 227 s. Five such restores at once on one disk took about 490 s each, and 250 s with 8 GB each and no soft limit.
- **The room between the two** is for what a large file writes before the kernel slows it down.
- **`GOGC` and `GOMEMLIMIT` change little:** 10 instead of 20, or 768 and 900 MiB instead of 256, gave the same memory and the same time, since a restore keeps every file in its memory.
- **On a machine with 4 GB** this is a limit and no reservation: 300000 files take about 300 MiB. A million beside a phone and apps may not fit.
- **`ErrMemory`** is a run the kernel ended. A move fails with it, as with `ErrInterrupted`.

## What a Place holds to

- `Reach.Pack` is how large new packs are, for places with few requests or many limits. `Reach.Why` is the word of a door of our own in front of a cloud: `ErrSignedOut`, `ErrLimited`, `ErrNoSpace`, `ErrRefused` or `ErrPlaceGone`. When a run fails, it counts before what the program says.
- `Reach` is asked before each piece of work and never kept. Folder and disk give `Folder`; a disk looks for its marker and answers `ErrPlaceGone` without it.
- An address gives `URL`, every host and port the program will ask for in `Ends` (Amazon's are the `dualstack` names), and its secrets in `Files`, never in `URL` (a password there is `ErrInvalid`), `Options` or `Env`. For S3 the file is the one of `AWS_SHARED_CREDENTIALS_FILE`, with `s3.bucket-lookup=path` and `s3.region` as options.
- For SFTP the file is `SFTP.File` and the option is `Word{Text: "sftp.command=" + SFTPCommand, Path: <name of the file>}`. The helper reads it with `ReadSFTP`, goes through `HTTPS_PROXY` when it is set, compares the host's key, and when it fails writes `HostKeyChanged`, `HostRefused` or `HostGone` as a line to its standard error, waits a second and ends with a code other than 0: restic drops the line when the helper ends at once.
- The names `NameArea` to `NameNewKey` belong to the engine.

## Secrets

`Secret` prints as `[secret]` under every verb of `fmt`, in JSON and in `slog`, also inside other structs. `Open` is the only way to its text (`TestASecretNeverPrintsItself`).
