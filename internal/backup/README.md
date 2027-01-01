# backup

Backups of Popcan and of its phone. `Service` is what both share (the turns, the folders, the start); `Popcan` (`Service.Own`) makes them on the [engine](engine/README.md) and its [places](places/README.md) (DECISIONS 369, 372). `internal/app/backups.go` wires them.

## Popcan's own backup

A backup is a snapshot of restic in an area, the folder `popcan` of a place. It holds

- `popcan.db`: a copy of the database made with SQLite's backup function while the server runs, call transcripts included;
- `calls/...`: the recordings of calls (`$POPCAN_DATA/calls`), only while the plan says so (`Sound`, off at first), as hard links;
- `stash.key`, when it exists, so a restore can open the Stash again;
- `skills/...` with `.git`, regular files only, and `assets/...`, the pictures;
- `agentdata/...`, `storage/...`, `appfiles/...`: what skills declared (DECISIONS 150), see below;
- `places.json`: the places with their secrets, which a new server only suggests (`Suggested`, `AcceptPlace`);
- `manifest.json`: format 3 (no other is read), id, time, version, parts, `contents`, and the name of the owner and the address, which the page of a new server shows.

**The way of a backup.** The row stands as `running`. Everything is put together in `backups/stage/<id>`, pictures as hard links. It is saved into the area on this server, or into each place when this server is none of them, and listed with its first area in one transaction. Then it is checked, and copied from here to the other places, each as soon as it answers. What still has to be copied, deleted, checked or mended is in the tables, so `pump` finds it after any stop. A piece that failed rests 5 minutes, then twice as long each time, up to 6 hours. While `pump` reads an area the status names no work, so whoever asks for something then waits up to 20 seconds (`turn`) instead of hearing `busy`.

**Turns** (`lanes.go`). One turn is for the work on this server: backups, restores, the area here. Each other place has a lane of its own, so a slow one holds up nothing else; `round` pumps this server and then every place side by side.

- In a lane a copy, a look or a removal (`rankPiece`) ends for a check or a trial (`rankAsked`), and both end for a test, a change or the removal of the place (`rankFirm`). What was cut begins again later. What a cut copy sent is mostly sent again, so a prune follows it.
- Work of this server that needs a place, a backup straight to it or a restore from it, takes the lane too (`claim`) and waits up to 2 minutes for what is firm.
- What changes the key everywhere needs the turn and every lane (`alone`).
- Areas are read by many and changed by one: a copy reads the area here (`reading`), a removal and a mending wait until nobody does (`sole`), and new readers wait up to 10 minutes for them. A mending, and a removal that has to make room, end the readers.
- `work` of the status is that of this server; `work` of a place is its own.

**The start.** `EnsureKey`, then `Run`. The first work of a server removes the containers of the one before (`Sweep`), then empties `stage`, `trial` and `restore.part`; when that is not possible no backup is made (`engine`). The locks of an earlier run go at the first access to each area. Then every area is read (`look`): the tables are a copy of what lies there, except pins, failed backups and the plan. An area on this server that no row names is listed (`find`), and no earlier key is forgotten before that. A backup the database did not know, after a move, a reset or a place that was added again, is kept for good (`pinnedFound`) until the owner lets it go, so the rules of a new server never thin out what an old one kept. The newest backup is copied to every place of the plan that lacks it. After a move the rows of this server's own place are about the disk of the other one: `EnsureKey` drops them once (`Options.Came`) and what lies here is listed instead, so no backup is called gone that is whole on the other machine. Rows of every other place stay, and a loss there is told as always.

**The key.** One key, `backup-keys/key.json` (0600), opens every area, also with plain restic. It is in no database, backup or export. It is `PCBK2` and seven groups of five letters: 145 random bits and six letters of a checksum that notices up to four wrong letters, so also two swapped ones (DECISIONS 407). A server that has backups or places and no readable key gets none by itself: the owner puts it back (`PutKey`, which tries it on the backups) or starts over.

- `ChangeKey` writes the new key beside the old one, then each area gets the new one, and only then loses the others (`rekey`). The old one is forgotten when no area needs it.
- `StartOver` begins new areas under a new key. When a backup lies in them, the earlier ones are given up: a folder is deleted, elsewhere everything in the area is. One with broken files is mended for that first; when it cannot be, it stays there and the owner is told.

**Sign-ins at clouds** (`signin_run.go`). A sign-in is one visit of the owner at the page of a cloud, at most four at once, in memory alone. The cloud is asked at its own pace until it answers, or the owner pastes a code. What was allowed waits 30 minutes for the place that names it (`signIn`) and goes with it; a place whose test failed may name it again. A place that was signed out (`signed-out`) takes only its own account. One that is suggested gets the new sign-in at once, since nothing else saves it. A `limited` place is shown and the owner is not told: it passes by itself. When a place goes, its grant is taken back unless another place has the same account.

**The plan** (`plan.go`): a preset (`light`, `full`, `off`, `own`), a cron schedule, how many days, weeks and months to keep, how often to check and to try a restore, and the places. The rules look at days: of two backups on one day the newer one counts. Pinned ones, those made before a restore, one made by hand until the next day is over, and one that lies nowhere whole are not counted and stay. With `off` the rules remove nothing that would leave a thing without its newest whole backup (`lastGood`). A place that refuses removals keeps its backups (`kept`).

**The first one** (`first.go`). While a thing has no backup, one is made as soon as it is of use: the owner said that the key is saved, or the plan has a place beside this server. Popcan's waits until `Options.Settled` says that the phone is up or is not to be, 30 minutes at most. The one of the phone is made by `internal/app` once the phone was up for 5 minutes and nobody uses it (`PhoneFirst`), that of an app 10 minutes after the app came (`AppDue`). Nothing begins before the areas on this server are read, so a server that has backups makes no second first one. One that failed rests like other work. `first` of the status says what it waits for, `Missing` names for the doctor what has none after a day.

**Checks.** After every backup and copy the structure is checked. In service time (`Upkeep`, the job `backups`) each area is pruned once a week, a part of its data is read back, and a trial restore unpacks the newest backup into `backups/trial/<place>`, opens the database and the Stash with it, and deletes it. Damage is mended from what is here and from another place; when packs stay broken the area is only read from now on and a new one begins. An area that is gone is never made again by itself, since that would hide the loss; the owner's test of the place does it.

**A restore** (`own_restore.go`, `apply.go`):

1. A restore that still waits is dropped, and the order is written to `restore.popcan`. What is here is backed up first (trigger `before-restore`, `lastRestore.copy`), or `copySkipped` says why not. A restore that fails deletes that copy again.
2. The snapshot is unpacked into `restore.part`: only the names above, no links, caps on entries and bytes (`DefaultLimits`), a sound database that this server can read (else `older` or `newer`). Only a trial restore tries the Stash key.
3. It becomes `restore/`, is synced, and `restore/PENDING` is written last. Until the next start it can be cancelled.
4. `ApplyPending`, before the database opens, moves the current data to `restore.previous/` and the staged into place, the database last. `restore/STARTED` names what it brings, so one that was cut goes on at the next start. A staging that is not whole is put aside (`restore.aside`), and the server starts with what it had and says `damaged`.

A restore that was cut before `PENDING` did not happen and says `interrupted`. The list of backups, the pins, the plan and the places are those of the server before the restore. A server that never had a plan has just moved: it takes the plan of the backup, and its pins for the backups that were found. `restore.previous` has the database and the Stash key only until the first look of the new server (`dropReadable`): the backup made before the restore has them, and the way back is to restore that one. Where there is none, or the server went on for more than an hour after it, they stay a day (`lastRestore.readableUntil`). Files of skills and recordings stay a week. `restore.aside` goes at the first look, and all of it at a reset (`Forget`).

- After a restore of the server the lists of what a phone holds (`fleet.ForgetLists`) are read from the phone again, since the backup may be of another one. Its pinned uid counts only for the data it was taken from (DECISIONS 354).
- Whether the phone is on outlives a restore too, in both directions: the restored database says what it was when the backup was made. `ApplyPending` saves the phone's row with the rows of backups and `KeepPhone` puts its state over the restored one, right after the database opens and before anything reads it. A server that had no phone yet counts as off. When the restored database has no phone, the saved row is put back whole, since the phone's container knows its token and the pinned uid of its system app must not be learned again. When both have one and this server has talked to its phone (`peer_uid` is set), the token, uid, limits, identity and CA of the old row stay, so a backup of another server does not cut this one off from its container; the name is the backup's (DECISIONS 262). When the replaced database cannot be read, the backup's word stands. `Recover` removes the file, so the owner's next choice counts.
- Server apps, their jobs, people and their sessions stay as they were too, with the passwords of the apps in Stash and their files in the workspace (`KeepApps`, right after `KeepPhone`): no backup holds the containers or the data of an app, and who was removed must not come back. Of the owner's sessions those that ended since stay ended, and the browsers that get push notifications are at most those of now, as they are now. Whether server apps are on is never taken from a backup, but stays as it is on this server. Only an "off" of the backup holds on another server. When the replaced database is another server's and knew no apps, the backup's apps are there as stopped, its running jobs have failed as `restored`, and sessions and invitations of people are gone. `restore.serverapps` says that this is still to be done.
- The servers joined now, the switch for them and the place of the phone outlive a restore (`machines.go`): they are as real as the phone, whatever the backup says. A server that never had any takes those of the backup, as after a move. Logins for a phone elsewhere are asked for anew.
- The owner's newest answers about Google services and Popcan Store outlive a restore: `ApplyPending` saves them to `restore.agreements` before the database moves (DECISIONS 162).

**Further disks** (`further.go`, `comes.go`). A place of the kind `disk` is a disk of this server.

- A disk below 10 GiB free takes no backup. That it is not connected is told by `internal/disks`, not here; the place only shows it. Work that fails while its disk is pulled is `away`, never damage.
- A copy of an app is made in the first disk of its plan that is connected, has room and shares no drive with the main disk (`firstPlace`); else on this server when the plan has it; else on a disk of the plan that shares the drive. All other places get it from there. A plan without this server needs another disk. A copy made on a disk comes to this server only when it fits with a tenth more and 5 GiB stay free.
- Nothing is planned while every disk of a plan is away, so the list does not fill with failures.
- **A disk that comes and goes** (`Options.Comes`) is away without an error. Once connected it gets what waited, and a new backup of each thing that is kept only on such disks and has none of the last 12 hours. Then what is due of the checks is done, `Options.Unplug` takes the disk out if only backups lie there, and the owner hears that it can be unplugged. After 14 days without it there is one message; what is kept only there is not late besides.

**What is late** (`late.go`). A thing whose plan is on is late when its second planned time since the last whole backup is six hours ago; the phone and weekly apps count in weeks of seven days. `backups/late.json` holds what no list knows: when the server was off, since when each plan holds, what was said. A stop shorter than one interval is added to the time, a longer one begins it anew, and so does a plan that was changed or turned on. `Options.Late` keeps one message in the Inbox for all of it, which calls the owner at most once a day and closes itself. `copied` of the status is the line at the top of Backups. A thing that is off is never late, and neither is a phone that is off. `Unkept` names shared folders that nobody decided about, each once.

**The owner hears** of damage, a place that is gone, full or shows another host key, another server that writes there, a missing key, a key file that was put back, and planned backups that failed twice in a row. The same trouble of a place is told once, also when more of its areas have it.

**Who may do what**: reading and `backups-own-create` need `backups.read` and `backups.write`. Everything about places and the key, the plan and pins is the owner's session alone; what deletes, restores, reaches a place or shows the key needs a recent sign-in (`TestWhoMayDoWhatWithPopcansBackups`). While something goes on the rest answers 409 `busy`; other refusals are 409 with a code: `not-done`, `pinned`, `duplicate`, `limit` or a `BackupTrouble`.

**Stops.** `Popcan.step` names every point at which a server can be cut. `stops_test.go` cuts it at each, and before and after each call of the engine, and starts anew. New work that writes gets a step.

## One part alone

`PutPart` puts one app of the phone, one skill or one page back while the rest goes on (DECISIONS 465). `parts_work.go` has the order for all of them, `parts_skill.go` and `parts_app.go` what they do. Files lie in `backups/parts/<id>`, the row in `backup_parts` says how far it is, and at most one part goes on.

1. `looking`: the part is taken out of the backup into `fetched/` and checked. Nothing here is touched. Limits: 4 MiB and 512 files of code, `DefaultLimits` for data, databases that pass `quick_check`, `packages.xml` up to 32 MiB with 5000 apps, 500000 files in 64 folders of depth for an app. 1 GiB of the disk stays free. From a place elsewhere this goes on without the turn of this server, so backups here need not wait for a slow cloud, and `DropPart` ends it. The app on the phone is checked again before anything is kept.
2. `keeping`: what is here is kept in `kept/`. For an app that is the archive the phone makes, with the keys Android keeps for it.
3. `putting`: the part takes its place. An error, or a server that stopped, makes it `undoing`.
4. `done`: `UndoPart` works for 7 days (`PartKept`), `DropPart` ends that earlier.
5. `undoing`: what was kept goes back. It may be cut and run again. While the phone is away it is tried again with longer rests, and no other part begins.

- **A skill or a page**: `Workspace.Offer` asks the owner about the code, which is never used by itself. Files of the backup go over those of the same name, all others stay. The new folder is made beside the old one and takes its place by a rename, while nobody has a database of that owner open; `moves.json` is written before the first rename. When code that is here is only refused (`ErrNotOffered`), the data still comes back and the part says `refused`. A skill that is gone comes back with code or not at all. What the owner accepted stays after an undo.
- **An app**: it must be on the phone, by the same signer (an earlier certificate counts) and no older than its data. Its data and its device-protected data are replaced, without its keys, its caches and its files in the shared storage. An undo gives the keys back too. An app that is gone by then, or came from another signer, gets nothing.
- `tidyParts` runs with each tick: it ends what the last server began and removes what nobody needs. Work that was cut before `putting` is `failed` with `interrupted`.
- A restore of Popcan keeps the rows of apps, since the phone may still wait for its data, and drops those of skills and pages, whose data it replaces as a whole. A restore of the phone ends those of apps in the same way.

## What skills declared

`Source.Collect` (wired in `internal/app/backupfiles.go`) adds the databases of skills, the stored files their patterns name and files of their apps on the phone through a `Pack`. Each becomes a `BackupContent` with files and bytes, or with `missing`: `missing`, `phone-off`, `app-missing`, `too-large`, `newer-image`, `failed`. One that fails never fails the backup.

A restore replaces these files one by one (`applyDeclared`); the old ones go to `restore.previous`, and files the backup does not have stay. A file that stands where a folder is needed, or the other way round, moves there too. App files wait in the data directory until `RestoreApps` can write them into an installed app with the same signer. `appFiles` of the status counts the apps that wait. `CancelRestore` drops them. Names are checked by `declaredName` (`FuzzDeclaredName`), the manifest by `readManifest` and `clean` (`FuzzReadManifest`).

## Copies of server apps

Each app has an area of its own, `app-<id>`, under the same key (`apps.go`). The runtime of the app reads and writes the data itself as an `engine.Visitor`; `internal/app/appcopies.go` joins the two.

- `SaveApp` waits for its turn, since an app may stand still for it, and is over when the copy lies on this server. The same id goes on with a copy that was cut. `WarmApp` is a read before that which nobody sees and the next copy removes.
- The plan of the owner comes first, then what the file of the app says (`AppWish`), then the light rules at the hour and in the places of Popcan's own backups. Copies before an update or a restore go by their day alone and count for no rule.
- `AppDue` and `AppTrial` say what the plan wants now; the jobs of the app do it. `TryApp` reads a copy for a trial without the turn; whatever has to change the area cuts it. `BringApp` reads the same way when it is not its turn and waits only when it was cut, since the app may stand still for its data. Before it takes long, `BringApp`, and the restore of the phone, read what is not known yet of the copies of apps on this server and in the same place (`lookFirst`), and in a place these looks go before copies and removals. How much an area elsewhere takes is asked after that. A look that fails holds nothing up, and when a place does not answer one, all of its looks rest. Then `AppRead` stays false.
- `spec.SharedOf` names the shared folders of a server. They are kept like an app, but their plan is off until the owner chooses one.
- `Create` while other work goes on lists the backup and begins after it; while something is put back or moves it is `ErrBusy`. `MissingAt` answers `popcan doctor`, which runs beside the server, from the database and the key.
- **To another server** (`arriving_apps.go`): the file has the newest copy of each app that has one, none is made for it. The first start after the restore adopts these areas and notes the apps in `backups/apps-arriving.json`. From a place they come when the owner accepts it. `ArrivingApps` names them until `AppArrived`. `LeftApp` says what is known of the copies of one: it has some, they are looked for, a place is not used yet, or there is none.
- `AppCopy.Waiting` are the places a copy still has to come to. `AppsBehind` names the apps whose newest copy still waits for one after 6 hours, for the doctor.
- The newest whole backup of a thing also waits for a place of the plan that has none of it yet (`promise`). `Places` sums these of apps, shared folders, the phone and Popcan.
- `AppState.First` says when an app without a copy gets its first: `now`, `phone` after that of the phone, or `key` once the backup key is there.

## Backups of the phone

They lie in an area of their own, `phone`, in the same places and under the same key (`phone.go`), and have a plan of their own without a time: service time makes the weekly one. `Phone` is what this package asks of the phone; `internal/app/bridge.go` is it.

- **A new place is asked about the phone too** while `machines.enabled` is on: `Places` answers `phone` with the size of its newest backup, and `BackupPlaceInput.Phone` puts the place into the phone's plan. `PhoneOnlyHere` is for the warning of the doctor: there is another place and no whole backup of the phone in it.
- **The way there.** Room is asked first, then the phone stops, restic reads its volume into the area here, and the phone starts. Everything else, the check and the copies to other places, happens afterwards. So the plan always names this server. An area here is needed because the phone is off only as long as the read takes.
- Trigger `weekly` (`CreateWeekly`, due when the last one is six days old), `manual`, `before-update` (label `app:<package>`; a failed one fails the update) and `before-restore`. The plan counts only the weekly ones: `light` keeps the newest, `full` 4 weeks and 3 months. Those before an update or a restore go after 7 days, the others and pinned ones stay.
- `StartPhone` lists its backup at once and waits for the work going on (`waiting` of the status), with the phone on. A second wish gets the same backup. While something is brought back, moved or begun anew it is `ErrBusy`. A server that stops meanwhile ends it as `interrupted`.
- A copy, a look or a removal in a place elsewhere gives way to work on the phone when it needs that place and begins again afterwards.
- When the area here cannot be mended, `phoneAnew` of the status says so until a backup lies in a new one. That is made as soon as the phone runs and nobody uses it (`PhoneAnew`, looked at every 15 minutes), not only in service time. With the plan `off` the next backup by hand makes it.
- A backup that is whole is good although the phone was slow to start afterwards; it is answered beside the error.
- **The way back.** `RestorePhone` makes a new volume and unpacks into it while the phone goes on. Then the phone stops once: its data is backed up when there is room (else `copySkipped`), and the volume is copied over it. The order stands in `restore.last`. A server that was cut before the phone was told to go on drops the volume and says `interrupted`; later it gives the order to the phone again.
- **A half phone never starts.** The fleet writes down that the data is not whole before it touches it, tries a cut restore again, and after the third failure keeps the phone off until another one succeeds (`fleet.ErrHalf`).
- The way back of an update of the phone's system stays a volume, `wayBack` of the status, for 7 days or until the next update. It is no backup and leaves with the server. Volumes nothing needs are dropped (`tidyPhone`).
- **A restore waits for the phone's server** up to 30 s before it begins (`reach`), since that server is back a moment after a restart. Else it ends with `phone-away` and nothing was touched.
- **A phone on another server** is off only for a copy of its data there; restic reads that copy afterwards and writes into the area here through `internal/machines/copies`. Its disk has to hold the copy (`RoomThere`), and what is brought back. A backup from a place elsewhere comes here first. Before a restore it is off twice, for its backup and for what comes back, since the backup is sent in between. `engine.ErrElsewhere` says that the other server failed, so no place is marked for it.
- `copies_test.go` cuts the server at each step of both ways, a row for each.

## Moving to another server

**Out** (`move.go`): `StartMove` copies one backup into an area of its own in `backups/move`, under the present key, and [export](export/README.md) shows that area as one tar. Without an `id` Popcan is backed up anew first, however new its last backup is. The file lies there for a day after its last reader. An app whose copy cannot be read stays out of the file, and `Things` says what is in it. With the phone its newest backup lies beside it as `areas/phone`, always made anew while the phone can be read (`newest`); `offered` says whether there is one.

**In** (`arrival.go`, `arrival_api.go`), only with the setup link and only while there is no owner. One thing goes on at a time and each state of `BackupArrival` is one page of the panel:

- A file comes in pieces to `backups/arrival/upload` and goes on where it ended, also after a restart. It is unpacked to `backups/arrival/in` and then deleted. A file put into `backups` by hand stays there.
- A place is only read: `places.Browse` lists what Popcans left there.
- The key opens every area found. It is kept in memory and becomes the key of this server right before `PENDING` is written; a key that already has areas here is kept beside it. `key.before` holds the key from before until the restart; a restore that is cancelled or cut gives it back.
- One that cannot be read is left out, and `partly` says so.
- `TakeArrival` stages the backup like any restore. The restart waits for the owner's word that the old server is off. Creating an owner ends all of it (`StopArrival`), since the restore would replace that owner.
- The phone (`arriving.go`) comes with it when it was chosen: the area with its newest backup lies in `backups/arrival` (from a place it is copied there) and `phone.json` names it. The first start after the restore makes that area one of this server and notes the order in `backups/arriving.json`. `bringArriving` restores it like any other backup of the phone as soon as the phone can be made; a stop of the server anywhere before the end of that begins it again. When that fails for any reason it is tried again with rests, and the owner hears of it once. As long as the note is there the phone does not start (`Coming`, `fleet.ErrComing`), since it would begin empty. The first restore of a phone that ends well removes the note, and so do one that ended halfway, a phone with data of its own and the owner's word (`BeginEmpty`). While nobody knows yet where the phone belongs (`wire.ErrAway`, as after a take-over before the owner's answer) nothing rests: every look tries again. `BringPhone` is that answer: the phone comes at once and is on afterwards.
- The places in the backup are suggested. `AcceptPlace` takes over every area the key opens there, 4 at a time; the one with the newest backup gets the new ones. What lies in the areas of the phone and the apps is known at once, and `Options.Coming` hears of it. `places.Off` is the owner's word on who is off, and decides whether a lock is taken away. `Suggested` says that a place is being read (`looks`) or why it is not used (`error`). A place behind the door that was added after the backup was made is suggested as well when that backup is read out of it (`Book.SuggestAlso`).

The old server must not write to the same places afterwards.

Whoever takes over the server has the key and everything in the backups. Keep the key apart from the backups: whoever has the whole data directory has both.
