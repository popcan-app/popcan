# fleet

The phone manager of `popcan server`. It keeps the single-phone row (`PhoneID = "phone"`) in the `devices` table (migration `00277_single_phone.sql`), drives a `devices.Provider` and holds the connections to the running phone's sidecar.

## Guarantees

- `ImagePending` pulls the configured image and says whether `UpdateImage` would change the phone, without stopping it (false while the phone has no container yet: its first start takes the current image).
- `EnsurePhone` creates the `phone` row lazily in SQLite (with a random `pcs_` sidecar token that is never logged or returned by the API) without touching the provider, while `Start`, `CreateSnapshot` and `UpdateImage` create the container if the provider does not have one yet.
- `MemoryMiB` answers the phone's stored memory limit (0 for none) from the row alone, never from the provider, so a stalled engine cannot hold up its caller (`internal/capacity` reads it every 10 s).
- `state` in the table is the desired state (`running` or `stopped`). `Run` starts the phone when its desired state is `running` and the provider reports it stopped; a phone that runs but was made for another boot of the host (`devices.StaleReader`: the binder's numbers moved) is stopped and started, which recreates its containers and keeps its data. It then reconciles every 10 s and on provider events. When the provider cannot be asked at that moment, as on Alpine after a reboot while Podman's socket is still `0600 root:root`, it asks again on every tick until it gets an answer (DECISIONS 194); a failed check of the boot is asked again the same way and logged once (DECISIONS 248). It does this only while nobody else starts, stops or updates the phone.
- A phone found stopped while its desired state is `running` ended by itself, whatever its exit code: `Get` reports `failed` (from the moment `Run` has taken the phone up once, so a reboot of the host is no failure). `Stop` stores the desired state before it stops, and puts it back when the provider fails.
- `Restart`, `Paused`, `UpdateImage` and the copies never change the desired state (DECISIONS 262). One of the first three runs at a time, another gets `ErrState`. `Start` and `Stop` meanwhile only store what the owner wants, which is followed at the end. During an image update that includes the check of the new image, so turning the phone off then does not look like a bad image. Work on data or the image stands in `devices.maintenance` while it runs; `Run` finishes what a server that ended left there before it starts the phone, at most three tries with a growing delay.
- Before each start the sidecar gets the token of the row through `devices.TokenWriter`.
- When the provider reports `starting` (Android up, sidecar down), `stopped` or `failed` while desired state is `running` and no maintenance runs, `Run` starts it again in the background with exponential backoff (10 s to 5 min; resets after 10 min up).
- `UpdateImage` stops the phone, takes the snapshot "Before image update", recreates it on the new image and waits for it to be ready; when it is not, the data and the old image come back. Once the new image runs healthy, the old image is removed right away through `devices.ImageRemover` (left alone while any container uses it) and older "Before image update" snapshots go, so updates keep one full copy of the data, not one per update; snapshots the owner made stay, since `CreateSnapshot` refuses that name to the owner (`ErrInvalid`).
- With a `devices.SidecarUpdater` provider, the running phone's sidecar is checked on first reconcile and every 10 min thereafter.
- Connection pool: one dedicated events connection reconnecting with 0.5 s–30 s backoff, plus pooled request connections (`PoolLimits.Open` default 8, `Idle` default 4) and up to 32 event subscribers (`EventsBuf` default 64). Reconnects emit `fleet.reconnected`.
- `peer_uid` is pinned on first connection when `hello.uid` matches the sidecar-observed uid; `isolation` / `isolationSubnets` rules are re-applied on connect.
- `Socket(ctx, name)` opens a sidecar socket (`screen`, `files`, `logs`, `appdata`) bounded at 6 concurrent streams (`sidecar.ErrBusy`).

## Sleep and wake

- `Touch` and `Watch` track panel/lease activity (`Viewers` counts open watches, `Ready` says the device API answers); `SleepIdle` stops the phone in `eco` or `on-demand` mode after `IdleMinutes`.
- `WakeForPush` wakes the phone on schedule (`WakeOff`, `WakeEvery15`, `WakeEvery30`, `WakeEvery60`) while asleep and stops it after quiet notification windows unless held (`Hold`) or leased. `Asleep` checks desired and cached state without a provider call.
- `Apart` gives a connection of its own for calls that wait long, at most 4 at once, so that nothing waits behind them on the shared one.

## Tests

`go test ./internal/fleet/` runs against `devices/fake` and an in-memory store.
