# backup

Backups of the Popcan server and its phone.

A server backup is a gzip tar in `$POPCAN_DATA/backups/<id>.tar.gz` (mode 0600) holding

- `popcan.db`: a consistent copy of the database made with `VACUUM INTO` while the server runs, call transcripts included; the recordings themselves (`$POPCAN_DATA/calls`) are in no backup;
- `stash.key`: the Stash key, when it exists, so a restore can open the Stash again;
- `skills/...`: the skills repository directory (`$POPCAN_DATA/skills`, `.git` included), regular files only, symlinks skipped;
- `agentdata/...`, `storage/...`, `appfiles/...`: what skills declared for backups (DECISIONS 150), see below;
- `manifest.json`: format 2 (format 1 still restores), id, time, version, parts, `contents` and the phone snapshots (`devices []BackupDeviceSnapshot`, kept backward compatible with historical manifests) taken through `Devices` (only when stopped at that moment; a scheduled backup never stops the running phone).

A phone backup (`CreatePhone`, trigger `before-update`) is the phone's snapshot (`phoneOnly: true`) and no archive; its `label` is `image` or `app:<package>` (a closed shape, `ValidLabel`). `Devices.SnapshotPhone` stops the phone for the copy when it runs, starts it again and waits until it reconnects; a failed copy fails the backup, which fails the update it was taken for.

Guarantees:

- One backup or restore at a time (`ErrBusy`). A backup that fails leaves no archive, a `failed` row with a short code (`failed`, `too-large`) and calls the `OnFailure` hook; one that completes calls `OnFinished`. Rows still `running` at start are marked `interrupted`.
- Archives are capped (`DefaultLimits`: 50 000 entries, 64 GiB).
- `Tick` runs a scheduled backup when the cron schedule (`backups.schedule`) has a due minute after the last scheduled backup (or after the service started), then prunes. A schedule that does not parse turns scheduled backups off. `Prune` keeps the newest `keep` finished, unpinned backups of the server and, separately, of the phone, and drops failed rows after 30 days; dropping a backup also asks `Devices` to drop its snapshots.
- Pinned backups (`Pin`) are never pruned and cannot be deleted (`ErrPinned`) until unpinned.
- Lists are newest first with keyset paging.
- Restore (`StartRestore`, in the background; `Restore` is the same work in the caller) is either phone-only (`phoneOnly: true`) or the whole server. With `phoneOnly` set (or for a phone-only backup) only the phone snapshot is restored through `Devices.Restore`, which stops a running phone for the copy and starts it again; no restart of Popcan is needed. Otherwise the archive is checked and unpacked into `$POPCAN_DATA/restore/`, the snapshots in `manifest.json` (`devices`) are restored, and `restore/PENDING` is written; `ApplyPending`, called by `popcan server` before the database opens, moves the current database, key and skills into `restore.previous/` and the staged ones into place. The audio of calls the restored database knows stays where it is; the rest moves to `restore.previous/calls/`, since `internal/calls` would sweep it. Nothing is there twice, so deleting a call or a line after a restore removes its only audio file. `CancelRestore` drops the staging. While a restore runs `Status.restoring` names it, with the percent of the archive read for a server restore (none for a phone copy); when it ends `Status.lastRestore` holds the result or an error code (`failed`, `damaged`, `key`). Without `Devices` the result says `devicesSkipped`.
- The owner's newest answers about Google services and Popcan Store outlive a restore: `ApplyPending` saves them to `restore.agreements` before the database moves (DECISIONS 162).
- `Extract` treats the archive as untrusted: only the names above, no links, no absolute or `..` paths, no duplicates, caps on entries and bytes, the database must start with the SQLite header; fuzzed by `FuzzExtract`.
- Encryption (`crypt.go`, DECISIONS 61): with a key set (`CreateKey`) every new archive is sealed to its X25519 public key; the private half is returned once as a recovery key (`PCBK1-…`, with a 2-byte checksum) and never stored. Format: `PCBK`, version 1, key id (8 bytes of SHA-256 of the public key), an ephemeral X25519 public key and a 15-byte nonce prefix, then 64 KiB chunks sealed with XChaCha20-Poly1305 under a key from HKDF-SHA256 over the shared secret, each nonce carrying the chunk counter and a last-chunk flag and the header as associated data, so a wrong key, a changed byte, reordered chunks, truncation and appended data all fail (`ErrKey`, `ErrArchive`; fuzzed by `FuzzOpen` and `FuzzParseRecoveryKey`). Restoring an encrypted archive needs its recovery key; `popcan decrypt-backup` decrypts one offline. `DeleteKey` stops encrypting new archives. Phone snapshots are volumes on the same host and are not encrypted.
- API: listing, status and creating need `backups.read`/`backups.write`; deleting, pinning and cancelling a restore are owner-only; downloading, restoring and setting or removing the key also need a recent sign-in (`428` otherwise), because the archive holds the Stash key. A phone-only backup has no archive to download (`409`).

`Devices` (nil-safe; nil means no device snapshots) is wired by the coordinator to the device platform; `FakeDevices` serves tests.

- Times in the API are Unix seconds.

## What skills declared

`Source.Collect` (wired in `internal/app/backupfiles.go`) adds the databases of skills, the stored files their patterns name and files of their apps on the phone through a `Pack`. Each becomes a `BackupContent` with files and bytes, or with `missing`: `missing`, `phone-off`, `app-missing`, `too-large`, `newer-image`, `failed`. One that fails never fails the backup.

A restore replaces these files one by one (`applyDeclared`); the old ones go to `restore.previous`, and files the backup does not have stay. A file that stands where a folder is needed, or the other way round, moves there too. `restore/STARTED` marks a restore under way and names what it brings: the database is moved last, after the key and the skills, so one that failed or was cut off at any point goes on at the next start, keeps what it already put into `restore.previous` and never takes what is already in place for the previous data. App files wait in the data directory until `RestoreApps` can write them into an installed app with the same signer; An app that is being installed waits too. `status.appFiles` counts the apps that wait. `CancelRestore` drops them. Names in the archive are checked by `declaredName` (`FuzzDeclaredName`).
