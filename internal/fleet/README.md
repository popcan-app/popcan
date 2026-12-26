# fleet

The phone manager of `popcan server`. It keeps the single-phone row (`PhoneID = "phone"`) in the `devices` table, drives a `devices.Provider` and holds the connections to the running phone's sidecar.

## Guarantees

- `ImagePending` downloads the configured image and says whether it is another one than the phone's, without stopping it (false while the phone has no container yet: its first start takes the current image).
- `EnsurePhone` creates the `phone` row lazily in SQLite (with a random `pcs_` sidecar token that is never logged or returned by the API) without touching the provider, while `Start`, `CreateSnapshot` and `UpdateImage` create the container if the provider does not have one yet.
- `Run` downloads the image of a phone that was never made (`devices.ImageFetcher`) as soon as the server runs, before anybody asks for the phone, and a `Start` meanwhile waits for that same download. It is the only one: `popcan-server` downloads the server's image alone (DECISIONS 355). A phone nobody wants on is not started by it, and after `Stop` the image is downloaded only for a start.
- When the phone was never made and its image is not here, `Start` stores that the phone is wanted on, answers at once, and `Run` downloads the image and goes on. `Device.Download` says how far it is or why it failed (`space`, `failed`), whether everything has arrived and is being unpacked, and when the next try is: 30 seconds after the first failure, doubling to 10 minutes; `Start` tries at once. A new try begins at zero, see `internal/devices/docker`. `Stop` ends the download and forgets a failed one. A copy asked for meanwhile is `ErrState`, and the phone is made with the settings its row has when the image is here. A host without binder downloads nothing, and the phone stays wanted, so that `Fault` keeps saying `host` until it runs (DECISIONS 335).
- While `Options.Coming` says that the phone of another server is to take the place of this one, `Start`, `Restart` and an update of the image answer `ErrComing`, and `Run` starts nothing. `Replace` puts a copy back and hands the data from before to its caller in the same stop.
- `Get` asks the provider. `Seen` is for loops: it answers from the last reading of `Run`, renewed every 10 s, on provider events and after a start or stop, and asks only when that is older than 20 s. `Connected`, `Ready` and `Features` are live in both. `Watched` is the manager with `Seen` as its `Get`, for `internal/netapply` and `internal/permpolicy`. `Glance` is `Get` for the panel: while the machine of a phone elsewhere says nothing, it answers after 2 s with what was read last. `Elsewhere` says that the phone is on another machine. While a stop goes on the state is `stopped`, whatever parts of the phone still run.
- `MemoryMiB` answers the phone's stored memory limit (0 for none) from the row alone, never from the provider, so a stalled engine cannot hold up its caller (`internal/capacity` reads it every 10 s).
- `state` in the table is the desired state (`running` or `stopped`). `Run` starts the phone when its desired state is `running` and the provider reports it stopped; a phone that runs but was made for another boot of the host (`devices.StaleReader`: the binder's numbers moved) is stopped and started, which recreates its containers and keeps its data. It then reconciles every 10 s and on provider events. When the provider cannot be asked at that moment, as on Alpine after a reboot while Podman's socket is still `0600 root:root`, it asks again on every tick until it gets an answer (DECISIONS 194); a failed check of the boot is asked again the same way and logged once (DECISIONS 248). It does this only while nobody else starts, stops or updates the phone.
- A phone found stopped while its desired state is `running` ended by itself, whatever its exit code: `Get` reports `failed` (from the moment `Run` has taken the phone up once, so a reboot of the host is no failure). `Stop` stores the desired state before it stops, and puts it back when the provider fails.
- `Fault` says why a phone the owner wants on is not up: a code, the exit code, the engine's own words and the last lines of its container (DECISIONS 286). It asks the engine, so it is for a page somebody looks at and for the host checks. Nothing is a fault while the phone is up, at work or turned off by the owner, nor before `Run` has taken it up, unless a start failed.
- `Restart`, `Paused`, `UpdateImage` and the copies never change the desired state (DECISIONS 262). One of the first three runs at a time, another gets `ErrState`. `Start` and `Stop` meanwhile only store what the owner wants, which is followed at the end. During an image update that includes the check of the new image, so turning the phone off then does not look like a bad image. Work on data or the image stands in `devices.maintenance` from before the phone stops until its end was told (`Options.Restored`, `Options.Copied`), and is on the disk before the work begins (`Options.Flush`); `Run` finishes what a server that ended left there before it starts the phone, at most three tries with a growing delay, then tells `ErrGivenUp`. A try the engine does not answer does not count (DECISIONS 365).
- A phone whose last stop is not over cannot be started (`devices.ErrState`). It shows `starting` for up to a minute then, counts as no fault and is tried again on every event and tick.
- Before each start the sidecar gets the token of the row through `devices.TokenWriter`.
- When the provider reports `starting` (Android up, sidecar down), `stopped` or `failed` while desired state is `running` and no maintenance runs, `Run` starts it again in the background with exponential backoff (10 s to 5 min; resets after 10 min up). After five starts within an hour it gives up, says so once (`Options.GaveUp`, `Device.gaveUp`) and leaves the phone `failed` until the owner starts or restarts it. The count is in memory.
- `UpdateImage` and `ImagePending` download the image while the phone goes on, one of them at a time (`ErrState`). `Device.Download` has `update` then and says how far it is; an image that is here already shows none. When it does not arrive it is asked for again after 30 seconds, one and two minutes; after the fourth try, on a full disk at once, the update fails. Until everything is here nothing about the phone changes, also when the context ends. `Start`, `Stop`, `Restart` and copies are not held up by it; what the owner chose meanwhile holds after the update, and only `Start` of a phone that is not made yet has to do with the first download (DECISIONS 360).
- Then `UpdateImage` goes on with `InstallImage`, which the night calls by itself after `ImagePending`; it asks no network and leaves a phone alone that has the image by then. It looks for space again, stops the phone, takes the snapshot "Before image update", recreates it on the new image and waits for it to be ready; when it is not, the data and the old image come back. Once the new image runs healthy, the old image is removed right away through `devices.ImageRemover` (left alone while any container uses it) and older "Before image update" snapshots go, except those `Options.Keeps` names, so updates keep one full copy of the data and those the owner pinned. `Options.Updated` is told when the copy may be listed, and `DeleteSnapshot` refuses the copy unfinished work may still put back (`ErrState`, DECISIONS 359); snapshots the owner made stay, since `CreateSnapshot` refuses that name to the owner (`ErrInvalid`).
- An update the owner started stands in the file `Options.Orders` until it ended, whichever server ended it. The next server takes it up, at most three times; one of the night is left to the next night.
- With a `devices.SidecarUpdater` provider, the running phone's sidecar is checked on first reconcile and every 10 min thereafter.
- Connection pool: one dedicated events connection reconnecting with 0.5 s–30 s backoff (at most 4 s in the first 3 minutes after the phone was started), plus pooled request connections (`PoolLimits.Open` default 8, `Idle` default 4) and up to 32 event subscribers (`EventsBuf` default 64). Reconnects emit `fleet.reconnected`.
- The server joins the phone's network (`devices.Reacher`) before each new connection and again after each one that failed. The bare connection may take 3 s, the rest of the greeting 20 s.
- `peer_uid` is pinned on first connection when `hello.uid` matches the sidecar-observed uid, together with the name of the phone's data (`devices.data_id`, `Provider.DataID`). It counts for that data only: when the phone has other data, the pin goes and so do the lists of `ForgetLists`. A restart, a new image and new containers keep both. A copy carries the uid of its data, and restoring it brings that uid back (DECISIONS 354); `isolation` / `isolationSubnets` rules are re-applied on connect.
- `Socket(ctx, name)` opens a sidecar socket (`screen`, `files`, `logs`, `appdata`) bounded at 6 concurrent streams (`sidecar.ErrBusy`).

## A phone on another machine

- `Device.away` says since when and why the machine of the phone does not do what this server says: `line` after 30 seconds without an answer, at once when nothing was heard of it since the server started; `version`, `replaced` and `moved` at once. `state` stays what was last known. `Running` is no then, and whatever needs the phone gets `ErrAway`, an `ErrNotRunning`, so that it waits or says so.
- Nothing of this counts as a failed start or a fault, and only `wire.ErrUnknown` as a try of unfinished work (`away.go`):
  - `wire.ErrAway`: nobody knows what the machine did. It is asked on every tick. A `Start` stores what the owner wants and answers.
  - `wire.ErrProtocol`: it did nothing, because it needs an update. The same.
  - `wire.ErrUnknown`: the order was cut off. The next tick looks how the phone is and orders again. Unfinished work and an update that end so three times are left alone, or taken back to the old image: the work itself may be what ends the machine.
  - `wire.ErrTerm` and `wire.ErrPlacement`: it listens to another server, or the phone was placed elsewhere. Popcan orders nothing by itself for five minutes; a `Start` by the owner tries and tells the error.
- Work on data or the image stays in `devices.maintenance` when its end is not known, and `Run` finishes it when the machine is back: a copy that may be half is dropped, a restore is done again, an update is settled. A restore the machine refused is over and is not done later. A new image that did not come up while the machine was silent at times is tried twice more before the old one comes back.
- `UpdateImage` answers `goesOn` instead of an error when the server ends or the machine goes away, and when an update another server began is still being finished.
- Connections to the phone go through `devices.Connector` when the provider is one.

- `Options.Line` is the word of the tunnel about that machine. It counts at once, so the phone and the machine are away and back together.

## Deleting

`Remove` stops the phone, deletes it with its data and the copies beside it, and leaves it turned off. The row stays, so its number of the placement goes on. A phone whose machine is away is not deleted (`ErrAway`); a deletion that was cut off is finished by the next one.

## On and off

- The phone stays on (DECISIONS 274). Only `Start` and `Stop` change that, and `Stop` notes since when it is off (`devices.off_at`). `Restart` of a phone the owner turned off is `ErrOff`, also while its first image is downloaded. `Off` tells it without a provider call, `WaitReady` waits for the device API and starts nothing.
- `RemindOff` tells once after a day off, then every week.
- `Used(within)` says whether somebody watched or touched the phone lately (`Touch`, `Watch`, `Viewers`).

## Copies

- `Paused` stops the phone, runs a copy or a restore and brings the phone back, also when that failed or whoever asked has left. `Device.work` names what runs. What a server that ended left is finished from `devices.maintenance`, where the size of the copy of an update stands too, since the provider tells a size only when it makes the copy.
- `Room` refuses a copy with `ErrNoSpace` before the phone stops, unless the size of the phone's data, a tenth more and 1 GiB are free. Without `Options.Free` or a known size it refuses nothing.

## Connections

- `Apart` gives a connection of its own for calls that wait long, at most 4 at once, so that nothing waits behind them on the shared one.

## Tests

`go test ./internal/fleet/` runs against `devices/fake` and an in-memory store.

## Moving the phone (`move.go`, `movesteps.go`, `moveback.go`)

`Mover` brings the phone with its data to another machine. The job is a row of `server_jobs`: before each step its name and what was found so far are written down, every step can be repeated, and the next server goes on. `Hold` runs before `Run`, so that a server that ended in the middle does not start the phone at its old side.

- The phone is on for `pull`, `prepare` and `warm`, off from `stop` to `trial`. `switch` is one transaction: the place, the way back for 7 days and the job.
- **On the disk first.** An order, a step, the switch, the end and every point of no return are flushed (`Store.Flush`) before the other side is touched, a phone stops or a trial starts. When the disk does not take it, the move ends there and nothing more is touched. `movepower_test.go` cuts the power at every point.
- **Said before the order.** A machine whose engine cannot carry a phone or start one on trial has the hard problem `move`, and `ErrUnsupported` never counts as a line that is cut. A second order is `ErrMoving`.
- **Two phones never run with one identity.** The old one has to say that it is off before the other starts, which stops by itself after 10 minutes unless `confirm` comes. To undo a move after its trial began, the other side has to say that it is off; a machine that does not answer makes the job wait with the code `off` until it does or `Off` brings the owner's word.
- A failure before `switch` is undone: what was made at the other side is deleted, now or by `watch`, and the phone is as it was wanted. A line that is cut gets 24 hours while the phone is on and 30 minutes while it is off. A phone of another name at the other side is `taken` and is not touched, and so is the same phone when no move of this server left it there.
- The other side runs on the image of now before the data gets there, and once more when the phone was updated during the copy. A copy of newer data never starts on an older Android.
- For another type of processor there is the step `fit` ([phonefit](../phonefit/README.md)). `Swaps` puts the files of the apps on the phone before the copy, so that phone has to be on when there are any. `trial` then also looks for Play services and a window of the browser, since "ready" does not say that they work.
- `Back` is a move over the old data. When the machine of the phone is away it is a `reclaim`: the old side starts as it was, after the owner said that the other machine is off. What the phone wrote since is lost.
- `watch` runs when no move does: it stops a phone on a machine where this server does not have it, lists it, and deletes only what a move left there, after its week, while the phone in use is well and no copy of the owner lies beside it. `Discard` is the owner's word for the rest.
- An undone move deletes the other side only when the giving side says that it has the data. Else a compared copy becomes a way back for a week, and a half one stays until the phone in use is well.
- `ErrKept`: nothing starts or makes a phone where a move left an old one that nobody decided about, nor for a phone whose machine was removed while its old side is there. The row keeps the data name and the placement until the owner goes back or deletes the old side; then `PhoneFree` frees it.
- A file the owner gave for another processor waits 7 days for the next try, for that version of the app only.
- A copy that is put back goes through `phonefit` too, so one of a server with another type of processor works. A look comes first: when it does not work, or finds nothing to change, the copy stays as it is.
