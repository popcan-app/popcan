# fleet

The phone manager of `popcan server`. It keeps the single-phone row (`PhoneID = "phone"`) in the `devices` table, drives a `devices.Provider` and holds the connections to the running phone's sidecar.

## Guarantees

- `ImagePending` pulls the configured image and says whether `UpdateImage` would change the phone, without stopping it (false while the phone has no container yet: its first start takes the current image).
- `EnsurePhone` creates the `phone` row lazily in SQLite (with a random `pcs_` sidecar token that is never logged or returned by the API) without touching the provider, while `Start`, `CreateSnapshot` and `UpdateImage` create the container if the provider does not have one yet.
- `Run` downloads the image of a phone that was never made (`devices.ImageFetcher`) as soon as the server runs, before anybody asks for the phone, and a `Start` meanwhile waits for that same download. It is the only one: `popcan-server` downloads the server's image alone (DECISIONS 355). A phone nobody wants on is not started by it, and after `Stop` the image is downloaded only for a start.
- When the phone was never made and its image is not here, `Start` stores that the phone is wanted on, answers at once, and `Run` downloads the image and goes on. `Device.Download` says how far it is or why it failed (`space`, `failed`), whether everything has arrived and is being unpacked, and when the next try is: 30 seconds after the first failure, doubling to 10 minutes; `Start` tries at once. A new try begins at zero, see `internal/devices/docker`. `Stop` ends the download and forgets a failed one. A copy asked for meanwhile is `ErrState`, and the phone is made with the settings its row has when the image is here. A host without binder downloads nothing, and the phone stays wanted, so that `Fault` keeps saying `host` until it runs (DECISIONS 335).
- `Get` asks the provider. `Seen` is for loops: it answers from the last reading of `Run`, renewed every 10 s, on provider events and after a start or stop, and asks only when that is older than 20 s. `Connected`, `Ready` and `Features` are live in both. `Watched` is the manager with `Seen` as its `Get`, for `internal/netapply` and `internal/permpolicy`.
- `MemoryMiB` answers the phone's stored memory limit (0 for none) from the row alone, never from the provider, so a stalled engine cannot hold up its caller (`internal/capacity` reads it every 10 s).
- `state` in the table is the desired state (`running` or `stopped`). `Run` starts the phone when its desired state is `running` and the provider reports it stopped; a phone that runs but was made for another boot of the host (`devices.StaleReader`: the binder's numbers moved) is stopped and started, which recreates its containers and keeps its data. It then reconciles every 10 s and on provider events. When the provider cannot be asked at that moment, as on Alpine after a reboot while Podman's socket is still `0600 root:root`, it asks again on every tick until it gets an answer (DECISIONS 194); a failed check of the boot is asked again the same way and logged once (DECISIONS 248). It does this only while nobody else starts, stops or updates the phone.
- A phone found stopped while its desired state is `running` ended by itself, whatever its exit code: `Get` reports `failed` (from the moment `Run` has taken the phone up once, so a reboot of the host is no failure). `Stop` stores the desired state before it stops, and puts it back when the provider fails.
- `Fault` says why a phone the owner wants on is not up: a code, the exit code, the engine's own words and the last lines of its container (DECISIONS 286). It asks the engine, so it is for a page somebody looks at and for the host checks. Nothing is a fault while the phone is up, at work or turned off by the owner, nor before `Run` has taken it up, unless a start failed.
- `Restart`, `Paused`, `UpdateImage` and the copies never change the desired state (DECISIONS 262). One of the first three runs at a time, another gets `ErrState`. `Start` and `Stop` meanwhile only store what the owner wants, which is followed at the end. During an image update that includes the check of the new image, so turning the phone off then does not look like a bad image. Work on data or the image stands in `devices.maintenance` while it runs; `Run` finishes what a server that ended left there before it starts the phone, at most three tries with a growing delay.
- Before each start the sidecar gets the token of the row through `devices.TokenWriter`.
- When the provider reports `starting` (Android up, sidecar down), `stopped` or `failed` while desired state is `running` and no maintenance runs, `Run` starts it again in the background with exponential backoff (10 s to 5 min; resets after 10 min up). After five starts within an hour it gives up, says so once (`Options.GaveUp`, `Device.gaveUp`) and leaves the phone `failed` until the owner starts or restarts it. The count is in memory.
- `UpdateImage` stops the phone, takes the snapshot "Before image update", recreates it on the new image and waits for it to be ready; when it is not, the data and the old image come back. Once the new image runs healthy, the old image is removed right away through `devices.ImageRemover` (left alone while any container uses it) and older "Before image update" snapshots go, except those `Options.Keeps` names, so updates keep one full copy of the data and those the owner pinned. `Options.Updated` is told when the copy may be listed, and `DeleteSnapshot` refuses the copy unfinished work may still put back (`ErrState`, DECISIONS 359); snapshots the owner made stay, since `CreateSnapshot` refuses that name to the owner (`ErrInvalid`).
- With a `devices.SidecarUpdater` provider, the running phone's sidecar is checked on first reconcile and every 10 min thereafter.
- Connection pool: one dedicated events connection reconnecting with 0.5 s–30 s backoff, plus pooled request connections (`PoolLimits.Open` default 8, `Idle` default 4) and up to 32 event subscribers (`EventsBuf` default 64). Reconnects emit `fleet.reconnected`.
- The server joins the phone's network (`devices.Reacher`) before each new connection, so the first one after an update does not wait for its time-out.
- `peer_uid` is pinned on first connection when `hello.uid` matches the sidecar-observed uid, together with the name of the phone's data (`devices.data_id`, `Provider.DataID`). It counts for that data only: when the phone has other data, the pin goes and so do the lists of `ForgetLists`. A restart, a new image and new containers keep both. A copy carries the uid of its data, and restoring it brings that uid back (DECISIONS 354); `isolation` / `isolationSubnets` rules are re-applied on connect.
- `Socket(ctx, name)` opens a sidecar socket (`screen`, `files`, `logs`, `appdata`) bounded at 6 concurrent streams (`sidecar.ErrBusy`).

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
