# fleet

The device manager of `popcan server`. It keeps the `devices` table (migration `00010_devices.sql`), drives a `devices.Provider` and holds the connections to each running device's sidecar.

## Guarantees

- A device row is written only after its spec passed `devices.Spec.Validate`; ids are `d` plus 10 random base32 letters and every device gets its own random sidecar token (`pcs_` prefix). The token is never logged or returned by the API.
- At most 64 devices (`devices.ErrLimit`). Unknown or malformed ids return `devices.ErrNotFound` before the provider is asked.
- `state` in the table is the desired state (`running` or `stopped`). `Run` starts devices whose desired state is `running` and that the provider reports stopped, then reconciles every 10 s and on every provider event.
- A device that should run and that the provider reports `starting` (Android up, the sidecar dead) is started again from the reconcile, in the background, after 10 s, 20 s and so on up to every 5 min; a device that stayed up for 10 min starts over. `Start`, `Stop`, `Delete` and this restart of one device never overlap, and the desired state is read again inside, so a device being stopped is not started.
- With a provider that is a `devices.SidecarUpdater`, every running device's sidecar is checked in the background on the first reconcile and then every 10 min (after a failure with the backoff above). The image is pulled first (`PullSidecar`) without holding the device, and only the comparison and replacement (`UpdateSidecar`) take the device's operation lock, never while another operation on that device runs; one check per device runs at a time.
- A row whose container is gone reports state `missing`; deleting it still works.
- Per running device: one dedicated events connection, reconnected with exponential backoff from 0.5 s to 30 s, and a pool of request connections bounded by `PoolLimits.Open` (default 8) with up to `PoolLimits.Idle` (default 4) kept idle. `Acquire` waits for a free slot until its context ends and then returns `ErrBusy`. A connection that failed is closed instead of returned to the pool.
- Events fan out to at most 32 subscribers per device, each with a buffer of `PoolLimits.EventsBuf` (default 64); a full subscriber loses events, it never blocks the others. `Subscribe` returns only once the events connection is up (up to 20 s). After every reconnect of the events connection (not the first connect) subscribers get `fleet.reconnected` (`EventReconnected`), because events in between are lost.
- `NetClient` is the sidecar's `netplan.Client` of a running device, pinned like every other call.
- `Stop`, `Delete` and a vanished container close the device's connections and subscriber channels.
- Hooks registered with `OnDelete` run in registration order after `Delete` removed the row, with a context that is not cancelled with the request, and never after a failed delete. The composition root uses them to drop what other packages keep per device (app data copies).
- `Counts` (total from the table, running from the last provider listing) feeds the shell status.
- The system app's uid is pinned on the first connection where `hello.uid` equals the uid the sidecar saw serving `@popcan.device` (column `peer_uid`, migration `00063_device_peer.sql`, written once and never replaced). From then on every sidecar request carries it, and a socket served by any other uid is refused (`sidecar.ErrPeer`, logged without content); the events connection keeps retrying with backoff. Devices on images without `hello.uid` stay unpinned.
- Once per connection, on devices with the `isolation` feature, the sidecar's port and the network listener ports (`netplan.IsolationPorts`) are registered with `net.isolation.set` so app uids cannot reach them before the listeners start. On devices with `isolationSubnets` the extra subnets the device already holds (`net.isolation.state` `extraSubnets`, the LAN netapply set) are sent back with the ports, so a reconnect never opens the server's LAN to apps; a device whose state cannot be read is not isolated on that connection and the apply sets everything.
- `Socket(ctx, id, name)` opens a side socket of the device (`screen`, `files`, `logs`, `appdata`) through the sidecar, pinned like every other call; at most 6 per device at once (`sidecar.ErrBusy` beyond), released when the returned connection is closed. Callers parse what comes back in `internal/deviceapi` (SEC-2).
- `Device.Ready` is the device's `ready` flag: from the events connection's hello (images without the flag count as ready) and set by the `device.ready` event; calls to apps, packages, contacts, calendar and display launches before it are held by the device for up to 60 s.
- `Device.Connected` and `Device.Features` come from the events connection's hello; callers gate optional device features on them.

## Tests

`go test ./internal/fleet/` runs against `devices/fake` and an in-memory store: lifecycle, invalid input, missing containers, snapshots, pool bounds and reuse, event fan-out with a slow subscriber, uploads, resuming desired state, reviving a half-started device, checking sidecars and the reconnect event.
