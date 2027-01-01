# serverapps

The apps that run on the owner's server beside the phone (MOD-1): what the API answers (`Service`), what the service stands on, the operations `server-apps-*` and `server-jobs-*`, and `Manager`, the service. `internal/app/serverside.go` builds it. Everything is behind `serverapps.enabled`, which is off; the operations then answer 409 with the code `off`, and so they do while `Register` got no service.

## What the service stands on

- `Runtimes`: the `run.Runtime` of a machine, `ErrUnavailable` when it is away. Empty is the machine of the server.
- `Options.Machines`: the machines an app can go to, one while `machines.enabled` is off.
- `Options.Opens`: where the page of an app opens once a plan runs, also before it is installed. `Options.Secure`: whether that is a secure address. `Options.Shelf`: the apps Popcan checked.
- `secrets.Store`: the Stash. `server_app_secrets` has the ids of the entries and never a value.
- `Digests`: what a tag means now. `Registry` asks the registry, on the internet alone and as nobody. One that names no digest in its answer is asked for the manifest, whose sum is the digest. A plan is kept with digests, so its hash, which the owner says yes to, names the very images. All registries of a file have 2 minutes together.
- `Files`: the files of an app. They live in the workspace, `server/<app>/` on main (`internal/app/serverfiles.go` over `internal/skills`); the tree of a plan names the version it was made from. They are written before the plan, one draft at a time. When the server stopped between the two, `settle` makes the plan at the next start.
- `ServerAppFiles.Own`: the owner's own files, `server/<app>/files/`, which the compose file mounts as `./files/<name>`, always read-only. Those it uses are in the plan by their SHA-256, so a changed one is a new version, and going back brings the old one. Who sends files without them leaves them as they are. One has at most 2 MiB, an app 10 MiB in 500, all apps 32 MiB, since every version stays in git; larger things belong into the app's own folder. `ready` brings the ones a machine lacks before it prepares a plan, so every job has them there: install, change, move, restore and going back.
- `FileService` (`files.go`, `api_files.go`): the own files of a version, changes of several files as one version, the history, uploads into the app's own folder, an app packed and brought in. An upload for a change waits in memory for a day, 64 MiB for all. A change names the version it was made from and is kept whole or not at all. Everybody but the owner brings 20 MiB of new bytes an hour at most, and no characters nobody sees. A package (`package.go`) has 12 MiB packed, and what comes out is counted, whatever it says of itself: no links, no other names than those of an app, 2 MiB a file. Its `GUIDE.md` is left out.
- The tables `server_apps`, `server_app_plans`, `server_app_secrets`, `server_app_names`, `server_jobs`.

`serverappstest` has fakes of the first, third and fourth, `runtest.NewFake` is a runtime, `internal/secrets/memory` a Stash.

## What the service does

- Whatever changes something writes a job and answers with it. One job runs for a thing (`app:<id>`), a second is `ErrBusy`. A job outlives the server: its step is written before it begins, and what it left behind is looked up at the machine.
- `Steps` are the steps of a job in their order. Before `switch` the old plan is the truth, after it the new one.
- `PutDraft` changes nothing that runs, and is `ErrBusy` while the app is removed. A draft nobody applied goes when the next one comes. `RefuseDraft`, for the owner alone, makes the plan that runs the newest one again and writes its files as the newest version; an app that never ran is removed instead. Its plan is there only when no line was refused and every variable has a value.
- The answer of `Check` and `PutDraft` names the parts of the plan and its page. The panel builds its form for memory and address from them and writes what the owner chose into `compose.override.yaml` as JSON, which the reader takes like any YAML; changes written by hand are left alone.
- `include.go` says what can be switched on and off (`include`), which pages there are (`pages`) and what the pack says beside it. `Wish` in the files somebody sends is written into the override by `Check` and `PutDraft` and is kept nowhere else. An app that is not installed and has no line of parts gets those of `AtFirst`, `Carried` keeps the lines over a newer version. A plan with a part that lacks another is never applied (`ErrParts`). What a copy or the way back would switch is in their `switches`.
- When an app with several pages is not well, `Notice.Pages` names those that do not answer. Settings at a further page are sent as from the address of that page (`Options.Address` with its key).
- `givePorts` gives the app and each of its further pages a port; `switchPlan` does it with the plan, so whoever switches one uses that. The page of a part that is off keeps its port.
- `Apply` takes the newest plan alone, else `ErrChanged`. What `spec.Wishes` names at an install and `spec.NeedsOwner` at a change needs `Yes` from the owner: without it the owner gets `ErrYes`, and a token's request is kept as `asked_at` and answered with `asks`, as is one for a plan that lacks a password only the owner has. This is worked out against what runs now, so a yes the plan got earlier does not count, and a new request takes that yes away.
- Nobody but the owner starts a plan that takes a password the app was given earlier and does not run with now (`held`): it may be another program than the one the password was given to. The plan says so with the wish `held-secret` or a change of a secret. A failed installation leaves its passwords, so an agent asks again after one.
- Everybody but the owner is held to `MaxDrafts` apps that never ran (`ErrFull`), `MaxDraftsAnHour` files kept and `MaxChecksAnHour` files checked (`ErrOften`), counted for all of them together, before a registry is asked, and forgotten at a restart. Requests for one app are one notice in the Inbox, which the next one rewrites.
- A removed app keeps its row, name, data and secrets. Another app of that name is `ErrTaken`; `Again` brings it back with the plan that ran, never with a draft that came after it. With its data the row goes, after its secrets, which the database insists on.
- A placement comes from `ServerAppPlacementNext`, which never gives one twice for a name, so that a late order hits nothing that came back. A machine may not know the newest one, so a removal with data goes down from it until the machine knows it.
- Log lines and names of an app are untrusted, and its secrets are taken out of its log.

## The jobs

`tidy` removes the images of a machine that no kept plan needs: after a job that swept or removed, and once a day. Plans are kept for 30 days, those of a removed app as long as the app is. An error is only logged, since the next time does it too.

`Manager.Run` takes up every job that is written down, one worker for each, at most two installations or changes on a machine at once. A job gives its place away before it starts the app, so one that waits for health holds up nobody. While the setting is off it does nothing, and a job at work rests at its next call of the machine, also when the engine ended under it: that is no failure.

- A server that stopped takes the job up at its step and does that step again; every step can be repeated. Only `check` ends as `interrupted`, since nothing had happened. `switch` writes the plan and the next step in one transaction.
- What fails before `switch`, or is stopped by the owner, goes back: `back` in the data of the job says why and is written before anything is undone. A change prepares and starts the old plan again, and leaves an old app alone that was never stopped. An installation takes its containers away and is a draft again, or removed, or stopped when an earlier one had left the app `failing`: such an app has data, which only a removal with data deletes.
- An installation whose app runs and does not get well stays as `failing` with its log. When it gets well later, `look` makes its plan the one that runs.
- Healthy may take 5 minutes, and 1 minute after a part reached its memory limit. A machine that does not answer is waited for 15 minutes, then the job goes back; going back waits without an end. Meanwhile the code of the job is `away`. What an engine or a helper refuses (`run.ErrRefused`) is asked for again for 1 minute, 15 on the way back, with the code `refuses`. What only the setup of the machine brings (`run.ErrHost`) ends the job at once with `host`. `waitsSince` says since when it waits (DECISIONS 568, 569).
- A change starts an app that was stopped. If it goes back, the app is stopped again.
- `Options.Decided` hears when the owner installs, changes, refuses or removes an app, so that open questions about it are closed.
- Codes of jobs and apps are the constants in `job.go`; any other code is the name of the step that failed.

`running` is an app whose runtime says healthy, so its page answers something else than that it still loads (502, 503, 504). Until then, after a restart of the machine too, it is `starting`; so it is for anybody who asks before the first look after a start of the server. The door lets visitors through to a starting app and tells those who get no answer that it starts.

An app whose stored plan cannot be read is `failing` or `stopped` with the code `unreadable`. The others do not notice. It can be stopped and removed, and its file sent again makes a plan it is installed with anew, over its data. One that was removed without its data cannot come back.

The room beside the other apps is what their runtime counts (`AppState.Memory`); an app a job works on counts as if it ran. From `check` on a job keeps the room for its plan (`claims.go`), and jobs look for room one after another, so two installations never take the same. An app without room stays wanted and starts by itself.

`look` writes down how the apps are every 30 seconds, and every 3 while an app is starting or its machine went away less than 10 minutes ago. It starts and stops nothing: an app that ended too often is left off by its runtime, and becomes `failing` here. A state it knows the reason of keeps that reason while the app stays off. The owner is told through `Options.Tell` once for each trouble, with the last lines of an app that ended, once for all apps that wait for memory, of an app or a part of it that fails its check after 10 minutes, of a machine that is away after 10 minutes, of an engine that refuses to run anything at once and once for the machine. Such an engine is restarted once (`Options.EngineAgain`) when no app and no job runs there. The last lines are those of the service that ended. A part that is left off while the page answers is the code `part-ended` of an app that runs.

A registry that has some trouble is asked twice more, and is `registry` or `registry-limit`, never `away`: that is the machine.

`stops_test.go` cuts the server before, during and after each step in `Steps`, and of going back. A new step has to call `Manager.at` with `during` after its first effect, or that test fails.

## The parts

`parts.go` has the kinds of job with a file of their own: copies (`copies.go`, `copying.go`, `api_copies.go`), new versions (`update.go`, `api_update.go`) and moves (`move.go`, `api_move.go`). Their steps are in `Steps`. One without work ends as failed with the code `not-built` and leaves the app as it was.

- A `part` says what a step does, what its failure means, how to go back and until when the owner can stop it. `job.go` does the rest: it writes the step down before it begins, takes it up again and ends the job.
- `stops_test.go` leaves out the kinds that `copies_test.go`, `update_test.go` and `move_test.go` list as not built. Whoever builds one takes it out there and gives it a scene.
- `ways_back` has the way back of a move or an update for 7 days, one row for each job that opened one. After a move it is the old side with its data, after an update the plan and the copy of before. `GoBack` takes the newest.
- A move needs room for the data and shared folders, a tenth of them, the images and 1 GiB; only the tenth and 1 GiB while the old side is still there. `Targets` says so, and `Move` answers `ErrFit`.
- Every move and every way back gets a new placement, in the transaction that writes the job. The app has it only from `switch` on (`ServerAppMove`).
- `server_app_versions` has what the last look at the registries found. No request of the panel asks a registry by itself.
- A change of any image is an `Update` as soon as there is a `Copier`, whichever way it comes (`Apply`). Services that come or go with a part are no such change (`OtherImages`). `Update` itself is `Apply` with a plan made from what the last look found.
- An `Update` goes back in three stages that `updateData` keeps, since none may be done again once the old version ran: the copy is brought beside, put in place, and the app started. When that fails the app is `Stopped` with the code `copy` (`isBroken`): `Start` and a `Change` refuse it, and a job that goes back keeps the code.
- `part.single` jobs wait for each other with the code `queued`. One that had begun when the server stopped does not wait, its app stands still.
- `browse` looks for new versions once a day for each app, an hour after a registry did not answer, and soon after the plan that runs changed: `change` forgets what was found before, and whoever switches a plan elsewhere has to do the same. It begins the updates the owner lets happen alone, and closes ways back of updates that are over. A plan a way back needs is not pruned.
- `compose.SetImages` writes other images into the files of an app and leaves the rest as it is.
- `Copier`, `Tags`, `carry.Opener` and `LineSpeed` are what the parts stand on; `serverappstest` and `carry/carrytest` have fakes.

`Arrange` sets up the sign-in with Popcan and the first settings in an app (DECISIONS 515 to 517, 556 to 558). `arrange_types.go` has the contract `arranger`, `signins_state.go` what the panel gets and the operation `server-apps-arrange`. `arrange.go` does the four steps, `arrange_steps.go` goes through the steps of the file as a new browser, `arrange_kinds.go` does those that change a document or run a program, `accounts.go` makes an account for each person in an app that knows nothing of Popcan, `arrange_place.go` answers the provider and opens the app for a person, and `signins_login.go` says which login somebody has there. `arrange_when.go` begins the job: after an install or a change of plan, machine, data or address, and again one and ten minutes after a failure. Then it takes the owner or a restart. Nothing waits for it, and an app whose sign-in with Popcan does not work opens with its recipe.

`arrange_messages.go` sets up messages and mail in the same job, within the step `settings`, and `Manager.Posts` is what the inbox asks for them. What goes wrong there is written down in `Options.Ways` and never fails the job. The owner's own setting is looked for every time and left alone; only a message that arrived makes a way work. While the disk of the app is away nothing is set up, what was cut off is wanted again, and the try does not count. Older data and a start without the data have every way set up again.

`people_logins.good_at` says how far the login of somebody is: when their account was joined or made, 0 for one the owner typed, -1 for one of Popcan's that is still to be made, -2 when the app refused to make it and does not take its password. Below 0 nobody is signed in with it. The next opening tries again, with the same login and password.

## Copies

- **Copy** leaves the app running when all that cannot be read then is written out first: the databases the file names, those Popcan knows by their image (PostgreSQL, MariaDB, MySQL, MongoDB) and the SQLite files of the other services. An app where none is found, where one could not be written out, that has a database Popcan knows no dump of, or whose file names services to stop, is read once while it runs and once more while it stands still. A stop of the server in between ends with the app running again.
- **The app stays open until the copy has its turn.** Backups are made one after another. `CopyOrder.Begins` is called once it is this one's turn and stops the app, for an update, a restore that keeps what is there and a copy alike (`inTurn`). Before that the job has the code `turn`. So `StepStop` is no step of an update: `StepCopy` stops the app.
- An app that stands still for a change, an update, a way back, a restore or a move is `updating` in the API (`Still`). No row has that state.
- Files in shared folders are in no copy of an app. `ServerAppDetail.shared` and `sharedDisk` say which and how much.
- **The shared folders of a server are one thing of their own** (`shared.go`), named by `spec.SharedOf`, which no app can be called. The plan is off until the owner turns it on. Its jobs are rows with the thing `shared:<machine>`; no app is stopped, and a job that a stop of the server cut begins again. A restore is `beside`, in a folder of its own, or `over`; `fill` puts only what is missing and is used for a lost server, where nobody is asked. A link is never followed, and a folder never takes the place of a file.
- `BringAll` orders every app with the code `no-data` back. `Options.Returns` does it for one, after the shared folders it uses.
- `Adopt` of an old side starts the app when it was on or its data was lost: the move that left the side turned it off, not the owner.
- An app is `away` at once when its machine is known to be (`wire.ErrAway`), and after 30 seconds when only calls fail. In the first 30 seconds of a server its apps are `starting`, since its machines still come.
- A copy has its name (`bk_`) in the job before it begins, so a job that goes on makes no second one.
- **Restore** brings the copy beside the folders of the app while it runs, stops it and keeps a copy of now for 7 days when the owner wants one, exchanges the folders by renaming, and starts the plan of then. When that plan is gone it takes the present one. Until `switch` everything goes back: the folders by the same renaming, the plan and whether the app ran.
- An app that is nowhere comes back the same way with a new placement: one that was removed, one its machine no longer has, and one whose machine is lost (`ServerAppRestore.machine`). The row names the machine and the placement only from `switch` on. When it fails on another machine nothing is left there.
- **Never empty by itself.** An app that ran and whose machine has nothing of it, as after a restore on another server, is `ErrNoData` for everything that begins with its data: a start, a restart, a change, an update, a copy, a move. The order looks, and the first step of the job looks again, since the machine may have been away. `look` gives it the code `no-data`; the owner hears of it only when the app was to run. A removed app is refused the same way while `Options.Waits` says that its copy is still to come, and when its machine never knew the app: before the backup place was read nobody knows of a copy. A restore brings the data, and `StartEmpty`, for the owner alone, does without: `Options.Empty` then ends the wait for the copy.
- `BringBack` is `ErrBusy` while a job works on the app, so that a restore under way is not taken for an app that is there.
- **Beside the app.** A job writes down that it may leave folders beside those of its app (`jobData.Beside`), and the next one takes that over. `keepClean` drops them once no job of the app runs, but never while the app is broken, as after a restore that could not go back, or removed with its data kept: what lies there may be the better half.
- **The trial.** Once a month the newest copy is brought beside its app after a planned one, with its databases loaded in containers without a network, and dropped again. The job is over then, so nothing waits for the trial: the next job of the app ends it, other copies go on, and one that was cut comes again with the next planned copy. The app itself is not started from it.
- `Remove` with data deletes the copies too, and the rows of those that failed. Why a copy was not made is in the log.

## Put away

`away.go` has the service, `away_job.go` the job `putaway` and the way back.

- `putaway` checks the room, copies while the app runs (`warm`), stops it and makes the last copy (`copy`), and brings that copy beside the app (`prove`). Up to `switch` every failure goes back and starts the app again. `AsIs` lets files that cannot be read and a proof that failed pass, never a missing copy; an app that is broken goes only that way.
- `switch` is one transaction. The rows of the app become one row of `server_apps_away` with a JSON of the rows, its entries of the Stash go to `server_app_away_secrets`, the row of the app is deleted and `Copier.PutAway` gives its copies the name `spec.AwayOf(id)`. So nothing else in Popcan has to know of apps that were put away, and the name is free. Several of one name may be put away.
- `remove` deletes the folders and does not give up: an app installed later under this name would find them. Until then the name is `ErrBusy` and the machine counts as used.
- An app whose machine is lost, or that has no data there, is put away with the newest copy there is (`awayData.Kept`), unproved.
- `BringAway` writes the rows back and the job, a `restore` with `awayData`, in one transaction, `ErrThere` while an app has the name. When the job fails, its end folds the app again. The way back takes the plan of the copy, and its files from the history of the workspace. An app that was failing comes back stopped with its last copy, running with an earlier one.
- `tidyAway` deletes what is over, tells the owner a week before, and settles a row whose job is gone. `until` 1 is one that is being deleted: nothing takes that back.

## Moving an app

`moving.go` has the steps, `leftsides.go` what is left behind.

- `warm` copies while the app runs, `last` and `compare` after it stopped, `trial` runs it at the new side with a deadline that machine keeps by itself, `switch` changes machine, placement and the way back in one transaction, `confirm` ends the trial. Until `switch` every failure goes back, after it none does: `confirm` waits for the new machine as long as it takes.
- Going back stops the new side first. When it does not answer, the app starts here only once the deadline of the trial is over by this clock and one minute more. The old side then gets a placement of its own, higher than the one that was given up.
- An app that the owner stopped moves without a trial and stays off.
- The old side stays for 7 days as a row of `ways_back`. A move back takes it as its base and copies what changed; `reclaim` starts it as it was, when the other machine was removed as lost. `keepClean` removes it after that, when the app is well where it is now; one the owner stopped is, when its machine has it as it should be. Until then it stays a day longer each time and can be gone back to, without an end when the machine of the app is lost: nothing else is left of it then.
- A new side that was given up is a row too, marked as abandoned: it is no way back and goes as soon as its machine answers. The first copy to a machine takes the way back to it away, since its data is written over.
- A shared folder goes along. One that has something in it at the other machine is refused (`shared-taken`), and it is deleted with an old side only when no other app there has it.
- The switch looks once more for apps that share a folder or a connection with this one: one may have come to the old side while the copy ran.
- An installation where an open old side of the same name is fails as `before`.

## Further disks

`seats.go` has what is special about an app on another disk. Its id is the `seat` of the row, of every slot and of an old side; the main disk is empty.

- `Check`, `PutDraft` and `Get` answer `seats` while the app has nothing anywhere and there is a choice. `Apply` takes `seat`; it is written in the transaction of the job. An installed app stays on its disk (`ErrState`), also when it is removed without its data and installed again.
- An agent may name a disk. When its plan needs the owner's yes, the disk is kept in the row of the draft and only suggested to the owner.
- A disk that is not connected is `disk-away`, never `no-data`: nothing is started, copied or deleted there (`run.ErrAway`). A job that has not switched goes back, and going back waits for the disk without an end. The owner hears of it from `internal/disks` once, not from each app.
- The machine starts a wanted app when the disk is back. `startWaiting` starts one that a job had left stopped there.
- A disk the owner forgot has no row in `disks`. Its apps are `no-data`: a restore or `StartEmpty` puts them on the main disk, and a removal with data asks nobody for that disk.
- An app that is nowhere comes back to the disk that has its data from before, else to the main one. While that disk is away the restore is refused.
- A disk that is connected and cannot be used is `disk-trouble`, told from `disk-away` by the row in `disks`. One without the files of the app is `no-data`, and a copy brings them back to it. One with files of an earlier app of that name is refused (`disk-left`).
- Before an app is prepared on another disk, `stand` stops it where it was.
- After a restore of Popcan the row follows the disk its machine names (`followSeat`).

## Several machines

- `Check` and `PutDraft` answer with `places` once there are two machines and the app has nothing anywhere: the room of each and what speaks against it (`machines.FitApp`). `Apply` takes `machine` from the owner alone; without it a new app goes to the machine of the server. A machine that does not fit is `ErrFit`.
- An app that is installed goes elsewhere by a move alone, since its data is there. An installation that was undone on another machine leaves nothing there and can go elsewhere the next time. One that ends before `prepare` does not wait for that machine.
- Shared folders and connections are between apps of one machine. A place on another is not offered, an installed app gets the refused line `elsewhere`, and the job looks once more before it prepares.
- `look` asks all machines side by side, another one for 30 seconds at most, so one that hangs holds up nobody's state.
- An app whose machine was removed as lost is `failing` with the code `lost`, and everything but its removal, its way back and a restore is `ErrLost`. The removal asks nobody. The panel offers its newest copy first. One that was removed after that is `no-data` and not installed anew without `StartEmpty`, since its data went with the machine. Such an app counts for nobody in `elsewhere`, so apps that shared a folder there come back in any order.
- Agents see no places, only the name of the machine an app is on.

## Files for an app

- `x-popcan.takes` names the folder an app takes new files from. `Takers` lists the installed apps that have one, `Give` puts a file there. It is refused while a job of the app runs, and for an app on another machine (`ErrElsewhere`).
- With a wait `Give` also looks whether the file left the folder, which is how such an app says that it took it. Whether it made something of it, only the app knows.

## Two apps

- `x-popcan.connect` lets a service talk to one of another app. The owner says yes to it with the plan, there is no list beside it. The app that is not there, or has no such service, is only said (`other-app-missing`): the connection begins when it comes.
- It goes around the rights of people: who may open the one app reaches the other as far as the one lets them.
- An app of another machine is as good as not there.
- A new app under the name of a removed one gets the connections others have to that name.

## The end of everything

- "Erase everything" writes `apps.erase` beside the database. `internal/app/appsengine.go` then has `Runtime.Erase` take every app, its data, the shared folders and the images, also when the setting was off or the server stopped meanwhile. Until that is done the apps are unavailable.
- A restore puts neither containers nor data of an app back, so `backup.KeepApps` leaves apps and people as they are on this server. On another one the apps of the backup are there as stopped, their running jobs have failed as `restored`, and nobody is signed in.

## Checked apps and the first sign-in

- Server apps come out of packs. `Options.Packs` (`Packs`, `pack_types.go`) has each once, by its name, and keeps the pack of an installed app when its source is gone. `internal/packs` is behind it (`internal/app/packapps.go`).
- `shelf.go` answers `server-shelf-*` from those packs: what each app needs and what this server lacks for it. Its file is installed as any other, through a draft.
- `more.go` answers `server-shelf-more` and `server-shelf-more-get` with the apps of the public list, each with `checked: false`. Their files are embedded and read once by the same reader as any file; one it refuses is left out and named in the log. Nothing here asks a server outside. `server-apps-draft-put` and `server-apps-check` ask the registries of the images, so the panel calls them for such an app only after Install.
- `similar.go` has the apps that do the same job as one of the shop, whichever of the two packs says so (`packfile.Alternatives`): six at most, those Popcan checked before others, and an id no source has is left out (DECISIONS 660).
- The icon of an app is in its pack, that of an app of the list in the binary. Pictures are fetched one by one when the panel shows them (`server-shelf-picture`, `Options.Picture`), at most three for the page of an app and one for the app the shop shows large. An app without a picture answers an empty list, and one that cannot be had is not found.
- `notice.go` waits for the notice about packs, which `internal/packs` keeps. Until the owner agreed no picture is named or fetched, and `Check` and `PutDraft` refuse the files of the shop for a new app (`ErrNotice`), for agents too. An app that is here already goes on with its updates.
- `ServerApp.Opens` is the link to press, `Address` with the path of the page.
- `ServerAppDetail.Card` tells the owner alone how to get in the first time: with the password Popcan made, by signing up first, or by what the file says. `server-apps-card-seen` keeps when it was seen, and until then `ServerApp.First` says so for an app that can be opened. `ServerAppDetail.QR` is its address for a phone, absent when only this computer opens it. `NoticeReady` tells the owner that an installation is done.
- `signin.go` tries the sign-in Popcan made once an app runs, with the steps `signIn` of its `test.json` and through `Options.Dial`, and with the heads of a browser that came through the door (`spec.Browser`, `spec.Web.Forwarded`), since Nextcloud refuses a sign-in without its `Origin`: after the first installation, and at a later start while the card says it was refused. A refusal of the first installation restarts the app once. What is left is `Card.Refused`; the installation is done all the same.
- `enter.go` signs somebody in who opens an app from the panel, and `signins.go` keeps what goes with it. `server_apps.owned_at` says that the app has an owner: the account Popcan made (`popcan.owner` among its secrets, with `owner_login`), one the owner told of, or somebody's we know nothing of. At 0 the next opening makes the account, with the password that is kept already when an earlier try got no answer. An app that answers 502, 503 or 504 gave none. How the last opening ended is kept in memory, by app and session of the panel.
- `about.go` works out from the plan what an app may reach. What a checked app does with it is said in its pack (`shelf.About`). Who makes an app comes from `shelf.Facts` where we say nothing ourselves.
- `ServerShelf.Fits` counts what the memory of this server holds, from `Options.Memory`, the room and the memory of each checked app. It counts as if no app ran, and leaves out apps that need a secure address while there is none. An offer that was removed and whose data is there has `Kept` and is not `Installed`.
- `ServerAppSecret.Gone` is a password that cannot be read any more. The plan that runs, sent again with a new value for it, is taken and started (`mended`).
- The mark (`Checked`) is worked out from the bytes of the file (`checkedFile`) and only for a pack of a trusted source; memory and the name of the page in the override do not count as a change. A plan keeps the version of the pack it was made from (`server_app_plans.pack_version`), and an installation, an update and a way back tell it to `Packs.Updated`.
- An app whose file is from a pack updates to the newest one there and to nothing else (`frompack.go`): no registry is asked, the override stays. When its file was changed here, `Packs.Merged` joins both. What does not fit is named (`ServerAppVersions.Misfit`: `changes`, `file` or `answers`), and the app stays as it is.
- Such a version comes by itself (`comesAlone`) only from a trusted source, three days after Popcan saw it first, to an app nobody changed, with images from the same places and without anything new to agree to. One with `person` never does. A `broken` app is neither installed nor updated (`ErrBroken`); one that was removed may come back to its data.
- An app that needs a secure address is refused without one (`ErrSecure`), unless it runs already.

## Setting up

- **Popcan does whatever it can decide or prove itself, and no model is called for that** (DECISIONS 477). `ownWay` (`setup_own.go`) says whether it can do all of it: a checked file nobody changed, nothing refused, nothing to answer, no wish. Then `BeginSetup` opens the chat, writes the draft and asks for the yes in one call, also with no agent connected.
- `BeginPack` is that way for a pack with more in it than an app, for the owner alone. It stops at the yes to the plan. What it cannot do without a question is `ErrNotAlone`, and it wakes no agent, also not when a step fails (`server_app_setups.alone`).
- After the yes `followOwn` goes through the steps of every first installation, own or an agent's: `signin`, `copy`, `end`. The step stands in the row (`step`), so a restart goes on from it. Each writes a note into the chat (`SetupChats.Note`), which wakes nobody.
- `calls` wakes the agent for one step that failed, once (`handed`), and for the wish of the owner after everything else. When nobody can be asked, the step stays open and the report says so.
- `setup_report.go` writes the report from the facts (`Proved`: a list and a code, the panel has the words). The sentences of an agent stay beside them and replace none.
- `Enter.Old` of a checked app is the password it comes with. It counts as replaced only once the app refuses it.
- `pageAnswers` opens the page, signed in where Popcan can. It is no browser: a page that breaks in its scripts passes.
- `SetupPage` counts what an agent reads before the first plan, `MaxPages` at most.

- `api_setup.go` has the contract (`SetupService`), `setup.go` its service. A setup is no state of the app: it is a row of `server_app_setups` with its chat, and may name an app that has no row yet.
- `ServerAppSetup.Facts` is what Popcan found, `Report` has what the agent says and, in `Proved`, what Popcan did. They are never mixed.
- `SetupChats` are the chats (`internal/agent/appsetup.go`). Popcan writes all their messages but the wish of the owner, and sends at most `MaxRounds` without a word of theirs.
- `SetupFiles` answers the files with their version, so that a draft of the agent is an `Edit` of that version and `ErrChanged` when somebody was quicker. `SetupText` is one own file without the passwords of the app.
- `By.Setup` is the agent of a setup. Its first installation always waits for the yes to the plan, whatever agents may do alone. No setup begins before the notice of the shop was accepted (`ErrNotice`).
- `recipe.go` is how an agent writes down a sign-in: `Check` refuses whatever could carry the password anywhere but into the login of the app, or use the owner's session to change something. It becomes a `shelf.Enter`; whether the page works in a frame is no word of a recipe.
- `buckets.go` is the side of the apps of a storage. `given` asks `Options.Storage` for the buckets of a plan at the check and before containers are made; the storages the owner chose stand in the job, and later calls name none, since a bucket stays where it is. `placed` turns the choice into the `use` line of the override and a new plan, which has to be the looked at one in everything else. `Options.Storages` and `Options.Buckets` are only for what the panel shows.
- `recipe_try.go` proves a recipe at the running app: a wrong password must fail, the account is made only when Popcan knows none, the right password must work, and no answer may hold it. Only then it is kept, for this very page of the app (`webPage`), and the door uses it (`keptRecipe`) where the shelf has none. The agent learns a code, a step and a status. `guess.go` writes a recipe from the forms of a page without an agent, and of those a link of the page leads to. `guess_script.go` does it for a page its scripts draw: they name the address of the login and the key the session is kept under. An address gets the password only after it refused one that is made up, and two possible keys are no guess, since no try can see what a page takes from its storage.
- `known.go` is about apps whose image brings a first password that no setting changes (`shelf.KnownOf`, by the image). Until it is replaced (`known_changed_at`) `Page` keeps the app behind Popcan's sign-in, and a plan that opens it to more people is refused. `Recipe.Change` replaces it with one Popcan made, and only a try in which the known one fails counts; the owner can do it too and give Popcan the new one. A copy made before that brings the old password back, so `putBack` forgets the change.
- `setup_follow.go` follows each setup on its own while its chat rests. In a setup of an app that runs already it tells the agent how a job ended, once. What it was told is `told_job`, so a restart repeats and loses nothing. A chat that was stopped, failed or waits for the owner hears nothing. A yes, a no, a removal and a word of the owner start the count of `MaxRounds` again (`SetupHeard`).
- `facts.go` has the facts, and the copy a setup may ask for: one of a small app is put back beside it at once, a big one waits for the monthly trial.

## Addresses

`addresses.go` has them. An app with a page gets the smallest free port in the transaction of its first `Apply` and keeps it until its row goes. Further pages have theirs in `server_app_page_ports` (`ports.go`); one whose part is off keeps it. When none is left, a page opens by its name alone. `server_apps.address` is what the containers that hold their address (`Plan.HoldsAddress`) were started with. When `Options.Opens` answers another one, the app is restarted once for each address and is `starting` until it answers. Apps that refuse a visitor by the new name (400 or 421, asked through `Options.Dial`) go first, at once and together; the others after two looks, one after another; stopped apps get it at their next start. `NoticeMoved` names them after the last. `inner_host` is what the runtime found (`AppState.Host`), forgotten with another plan.

## Passwords

`check` makes those with `make` (`password`, or `key` for 64 hex digits), each once: a value that is gone from the Stash is not made again, because the data of the app knows the old one, and has to come from the owner (`ErrValue`). They stay through changes and a removal without data. The log is cleaned by `signin.Mask` with the values of the app.

## Rights

Agents have six tools over the same rights (`internal/toolbox/serverapps.go`), which are never the owner to this service. `server.read` lists apps, jobs and logs, `server.draft` checks and keeps files, looks for new versions and asks the owner for them, `server.run` applies, starts, stops and restarts; these four ask the owner by the answers for all agents. Updating, removing, showing a password, agreeing, refusing a draft, giving passwords, bringing back and stopping a job are the owner's session's; deleting data and showing a password need a recent sign-in.

`Manager.Returned` is told of a server that joined again as itself: at the next look its apps that should run and were stopped there are restarted.
