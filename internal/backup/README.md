# backup

Backups of Popcan, and the copies of its phone. `Service` is what both share (one piece of work at a time, the folders, the start) and the copies of the phone; `Popcan` (`Service.Own`) is Popcan's own backup on the [engine](engine/README.md) and its [places](places/README.md) (DECISIONS 369, 372). `internal/app/backups.go` wires them.

## Popcan's own backup

A backup is a snapshot of restic in an area, the folder `popcan` of a place. It holds

- `popcan.db`: a copy of the database made with SQLite's backup function while the server runs, call transcripts included; the recordings (`$POPCAN_DATA/calls`) are in no backup;
- `stash.key`, when it exists, so a restore can open the Stash again;
- `skills/...` with `.git`, regular files only, and `assets/...`, the pictures;
- `agentdata/...`, `storage/...`, `appfiles/...`: what skills declared (DECISIONS 150), see below;
- `places.json`: the places with their secrets, for a new server; nothing reads it yet;
- `manifest.json`: format 3 (no other is read), id, time, version, parts and `contents`.

**The way of a backup.** The row stands as `running`. Everything is put together in `backups/stage/<id>`, pictures as hard links. It is saved into the area on this server, or into each place when this server is none of them, and listed with its first area in one transaction. Then it is checked, and copied from here to the other places, each as soon as it answers. What still has to be copied, deleted, checked or mended is in the tables, so `pump` finds it after any stop. A piece that failed rests 5 minutes, then twice as long each time, up to 6 hours. While `pump` reads an area the status names no work, so whoever asks for something then waits up to 20 seconds (`turn`) instead of hearing `busy`.

**The start.** `EnsureKey`, then `Run`. The first work of a server removes the containers of the one before (`Sweep`), then empties `stage`, `trial` and `restore.part`; when that is not possible no backup is made (`engine`). The locks of an earlier run go at the first access to each area. Then every area is read (`look`): the tables are a copy of what lies there, except pins, failed backups and the plan. An area on this server that no row names is listed (`find`), and no earlier key is forgotten before that. A backup the database did not know, after a move, a reset or a place that was added again, is kept for good (`pinnedFound`) until the owner lets it go, so the rules of a new server never thin out what an old one kept. The newest backup is copied to every place of the plan that lacks it.

**The key.** One key, `backup-keys/key.json` (0600), opens every area, also with plain restic. It is in no database, backup or export. A server that has backups or places and no readable key gets none by itself: the owner puts it back (`PutKey`, which tries it on the backups) or starts over.

- `ChangeKey` writes the new key beside the old one, then each area gets the new one, and only then loses the others (`rekey`). The old one is forgotten when no area needs it.
- `StartOver` begins new areas under a new key. When a backup lies in them, the earlier ones are given up: a folder is deleted, elsewhere everything in the area is.

**The plan** (`plan.go`): a preset (`light`, `full`, `off`, `own`), a cron schedule, how many days, weeks and months to keep, how often to check and to try a restore, and the places. The rules look at days: of two backups on one day the newer one counts. Pinned ones, those made before a restore, and one that lies nowhere whole are not counted and stay. A place that refuses removals keeps its backups (`kept`).

**Checks.** After every backup and copy the structure is checked. In service time (`Upkeep`, the job `backups`) each area is pruned once a week, a part of its data is read back, and a trial restore unpacks the newest backup into `backups/trial`, opens the database and the Stash with it, and deletes it. Damage is mended from what is here and from another place; when packs stay broken the area is only read from now on and a new one begins. An area that is gone is never made again by itself, since that would hide the loss; the owner's test of the place does it.

**A restore** (`own_restore.go`, `apply.go`):

1. A restore that still waits is dropped, and the order is written to `restore.popcan`. What is here is backed up first (trigger `before-restore`, `lastRestore.copy`), or `copySkipped` says why not. A restore that fails deletes that copy again.
2. The snapshot is unpacked into `restore.part`: only the names above, no links, caps on entries and bytes (`DefaultLimits`), a sound database that this server can read (else `older` or `newer`). Only a trial restore tries the Stash key.
3. It becomes `restore/`, is synced, and `restore/PENDING` is written last. Until the next start it can be cancelled.
4. `ApplyPending`, before the database opens, moves the current data to `restore.previous/` and the staged into place, the database last. `restore/STARTED` names what it brings, so one that was cut goes on at the next start. A staging that is not whole is put aside (`restore.aside`), and the server starts with what it had and says `damaged`.

A restore that was cut before `PENDING` did not happen and says `interrupted`. The list of backups, the pins, the plan and the places are those of the server before the restore. A server that never had a plan has just moved: it takes the plan of the backup, and its pins for the backups that were found. `restore.previous` and `restore.aside` hold the Stash key; they go after a week, and at a reset (`Forget`).

- After a restore of the server the lists of what a phone holds (`fleet.ForgetLists`) are read from the phone again, since the backup may be of another one. Its pinned uid counts only for the data it was taken from (DECISIONS 354).
- Whether the phone is on outlives a restore too, in both directions: the restored database says what it was when the backup was made. `ApplyPending` saves the phone's row with the rows of backups and `KeepPhone` puts its state over the restored one, right after the database opens and before anything reads it. A server that had no phone yet counts as off. When the restored database has no phone, the saved row is put back whole, since the phone's container knows its token and the pinned uid of its system app must not be learned again. When both have one and this server has talked to its phone (`peer_uid` is set), the token, uid, limits, identity and CA of the old row stay, so a backup of another server does not cut this one off from its container; the name is the backup's (DECISIONS 262). When the replaced database cannot be read, the backup's word stands. `Recover` removes the file, so the owner's next choice counts.
- The owner's newest answers about Google services and Popcan Store outlive a restore: `ApplyPending` saves them to `restore.agreements` before the database moves (DECISIONS 162).

**The owner hears** of damage, a place that is gone, full or shows another host key, another server that writes there, a missing key, a key file that was put back, and planned backups that failed twice in a row. The same trouble of a place is told once.

**Who may do what**: reading and `backups-own-create` need `backups.read` and `backups.write`. Everything about places and the key, the plan and pins is the owner's session alone; what deletes, restores, reaches a place or shows the key needs a recent sign-in (`TestWhoMayDoWhatWithPopcansBackups`). While something goes on the rest answers 409 `busy`; other refusals are 409 with a code: `not-done`, `pinned`, `duplicate`, `limit` or a `BackupTrouble`.

**Stops.** `Popcan.step` names every point at which a server can be cut. `stops_test.go` cuts it at each, and before and after each call of the engine, and starts anew. New work that writes gets a step.

## What skills declared

`Source.Collect` (wired in `internal/app/backupfiles.go`) adds the databases of skills, the stored files their patterns name and files of their apps on the phone through a `Pack`. Each becomes a `BackupContent` with files and bytes, or with `missing`: `missing`, `phone-off`, `app-missing`, `too-large`, `newer-image`, `failed`. One that fails never fails the backup.

A restore replaces these files one by one (`applyDeclared`); the old ones go to `restore.previous`, and files the backup does not have stay. A file that stands where a folder is needed, or the other way round, moves there too. App files wait in the data directory until `RestoreApps` can write them into an installed app with the same signer. `appFiles` of the status counts the apps that wait. `CancelRestore` drops them. Names are checked by `declaredName` (`FuzzDeclaredName`), the manifest by `readManifest` and `clean` (`FuzzReadManifest`).

## Copies of the phone

A copy is a volume beside the phone's, not encrypted, and a row of the table `backups`.

- Trigger `manual` (`Start`), `before-update` (`CreatePhone`, `label` is `image` or `app:<package>`) or `weekly` (`CreateWeekly`, DECISIONS 274). `Devices.SnapshotPhone` stops a running phone for the copy, starts it again and waits until it reconnects; a failed copy fails the update it was taken for. A finished copy is kept, and answered beside the error, when only the start afterwards was slow.
- `WeeklyDue` says when the last good weekly copy is six days old. One is kept, and the old one goes only after the new one is there. `Prune` keeps the newest copies made before updates (`backups.keepPhone`). Copies made by hand and pinned ones stay.
- Copies that no row names are listed as made by hand, at every start and whenever the list of the phone is read. The copy an update of the phone's system makes for its way back is listed as `before-update` with the label `image`; the next update replaces it, unless it is pinned (`KeepsCopy`, DECISIONS 359).
- `StartRestore` puts a copy back through `Devices.Restore`; no restart of Popcan is needed. The order stands in `restore.last` and is given to the phone again at the start (`Resume`), which ends it through `RestoreEnded` (DECISIONS 365).
- Rows still `running` at a start say `interrupted` (`Recover`).

## Moving to another server

Stop Popcan on both. Copy `backups` and `backup-keys` of the old data directory into the new one before the new server's first start, with their owner and rights. The backups are in the list there, and one is restored as usual. The old server must not write to the same places afterwards. The copies of the phone never leave their server.

Whoever takes over the server has the key and everything in the backups. Keep the key apart from the backups: whoever has the whole data directory has both.
