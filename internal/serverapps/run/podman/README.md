# podman

`run.Runtime` over an engine of its own: a rootless Podman that runs as the user `popcan-apps`, beside the one of the phone. `host/` sets it up; `DefaultRun` and the constants beside it are the places it uses. Behind `serverapps.enabled`: `internal/app/appsengine.go` makes the `Runtime` when that is on for the first time.

- `New(Config)` asks nothing. `Run(ctx)` has to run as long as the server does: it does what this engine does not. `Said` hears of a reached limit, an app that was given up and a disk that gets full.
- **The number in `/run/popcan-host/apps`** is what all apps together may take. Root's script writes it when the engine starts and removes it before the engine stops. Without it every call is `ErrUnavailable`, so a stop of the engine is not taken for crashes.
- **Sockets are opened by `open` alone.** Whoever breaks out of an app owns the folders of both sockets and could put a link to the machine's own engine there. No link is followed, the owner has to be the apps' user, and the connection goes to what was looked at.
- **State** is `apps.json` with the placement, the plan prepared last, the one that runs and whether it should, and the plans beside it with references where secrets belong. Containers are named by a mark, which changes with the plan and with the value of a secret.
- **Secrets** are given to Podman's own store and from there to variables and files. `inspect` does not show them. A secret inside a command is visible in the container's configuration.
- **Before a service begins** its container is set up (`init`) and a container of ours looks from inside at what the kernel mounted. A folder that turned out to be another one stops the start with `ErrFolder`. A look before the mount would not help: another service can make a link at any moment. For the same reason Podman starts nothing again by itself; `Run` does, with the same look.
- **Memory of a process inside:** the kernel ends the process that needs too much, and the service often goes on without it. The counters of the containers' cgroups say so (`Config.Cgroups`, which `host/` mounts read-only): `Said` hears of it once a minute at most, and `ServiceState.Memory` stays set for that run. A service that ends within a minute of it is taken to have ended for want of memory.
- **Restarts:** at once, then 5 seconds later each time. Three ends within 10 minutes stop the app: `failing` with `WhyEnded`, whatever its exit code, and it stays so after a restart of the machine.
- **A service is done** when it ended with 0 by itself, its file asks for no restart and `Run` saw it end while the app was wanted. That is written down (`record.Done`), since a stop of the machine leaves the same exit code; without it the service begins again. When the service of the page is done, or every service, the app is `failing` with `WhyEnded`.
- **A plan that cannot be read** costs its own app: the others go on, its room still counts, and it can be stopped and removed by the labels of its containers. It is `WhyPlan` until `Prepare` writes a plan again.
- **localhost** is `127.0.0.1` alone in a container. Podman would add `::1`, where an app that listens on IPv4 does not answer.
- **Memory:** an app that does not fit any more after a restart is left off with `WhyRoom` and comes back by itself as soon as it does, the oldest first. The room of an app that was stopped is kept for it for a minute. `AppState.Memory` is what each app counts for.
- **Health:** the check of the file or the image, asked by `Run`. Without one a service is healthy after 10 seconds, the one with the page when it answers HTTP too. A failed check stops and restarts nothing, and one that cannot be asked counts as failed. A service others wait for has 5 minutes, then `ErrNeeds`.
- **Networks:** one per app, apart from the others, with the private ranges unreachable; `closed` without a way out. Nothing is published.
- **Connections:** a network for each, `popcan-link-*`, with the two services in it and no way out. The other one has the name `<service>.<app>.internal` there, which no name of the internet can be, and every container has that as its host name too, since the engine puts host names into each network: a short one would mix up the `db` of two apps. The two reach every port of each other, in both directions. A network goes with the app that asked for it. A connection that cannot be made stops the app that asked for it, not the other one.
- **Images** go with `Sweep`, which gives way to a download or a preparation.
- **Pipes** (`internal/serverapps/pipe`) are the only way in. `Dial` opens one; the first byte written goes to the app.
- **Disk:** below a tenth or 5 GiB nothing is pulled, below 2 GiB nothing is prepared either, so an app can still be started to delete its files. Below 2 GiB, while the room still shrinks, the app that grew most since the last look is stopped, and none that did not grow by 64 MiB. A look comes every 30 seconds, every 5 while the disk is low. What the file system keeps for root does not count as free, although the engine says so. Measuring has a loop of its own, since very many files take minutes.
- **Stops that were cut off** by a crash of the server are finished by `Run`. An app that cannot be brought up after a restart is tried again every 30 seconds, and is `failing` meanwhile, with `WhyDisk` when the disk was full.
- **After a restart** apps come up three at a time, the ones that were started longest ago first; the others are `starting`. The next one begins when one before is healthy, or after 20 seconds, so that one bad app does not hold up the others for long.
- **A `Start` whose context ended** leaves the app as far as it came, so the server can stop at once. The app stays wanted, and the next `Start` or `Run` goes on.
- **Sizes** of the apps' folders are in `AppState.Disk`, 0 until they were measured: soon after an app came and with the looks at the disk. `Shared` and `Images` beside it are what a move takes along too: the shared folders of the plan, by the first part of their names, and the images of its containers.

## Copies

`copies.go`, `databases.go` and `restic.go`. restic runs beside the apps in a container of the Popcan image that has no network but the fence, whose only way out is the door of the backups (`internal/machines/copies`): on this machine through memory (`Config.Backups`), on another one through the tunnel.

- **Dump** runs the database's own program inside its container with fixed arguments (`kinds`), with the login from the container's own variables or files. Nothing of the plan gets into the script. SQLite files are copied with the backup function of SQLite by a container of ours. The dumps lie in `data/<app>.copy` until the next `Save` is over.
- **Save** reads the folders and the dumps. The folders the file leaves out, and the data of a database that has a dump, are hidden behind an empty mount. `popcan.json` in the copy says what is what. A folder that is left out stays in when one inside it belongs into the copy, and a database whose folder others write to has no dump. A `Save` that should have dumps and finds none refuses.
- **Bring** refuses when the disk would become nearly full. It makes everything new in `data/<app>.<job>`: folders with their owners, SQLite files at their place, and each dump loaded into its database, which runs alone, without a network and with 1 GiB of memory or more on the new folder. So settings somebody changed inside the data folder of a database do not come back.
- **Swap** exchanges the folders one by one with `RENAME_EXCHANGE` and knows them by their inodes, so it can be repeated and turned back after a cut at any point. What the copy left out goes over to the new side.
- Containers and secrets of copies carry the start of the server they belong to; `Run` removes those of an earlier one.

`Health.StartInterval` is not here yet.

## Records of before

- A helper that joins again begins with the apps of its earlier bond. `Belong` marks them: they are off, their placements bind nobody, and `Prepare` of the same name is `ErrBefore` until they are removed, so that no data is taken over in silence.
- An `apps.json` that cannot be read is kept as `apps.json.broken` and the list begins anew. Containers without a record are stopped by their label, and their images are not swept.

## Copies between machines

`carry.go` runs one container for each folder and side, without a network, with 512 MB and the socket in the folder of the app's doors. The taking side is refused while the app runs, a start ends it, and what is older than 26 hours was forgotten and is removed. When the disk is nearly full, copies to this machine end before any app does. The end of a trial also ends a start that still waits for a service.

`scripts/it-apps.sh` (`make it-apps`) runs the tests with the tag `it` in a container made like the machine: its Alpine, its packages and the scripts of `host/`. An older Podman, such as the 5.7 of Ubuntu 26.04, does not know the unreachable routes of the networks and refuses them.
