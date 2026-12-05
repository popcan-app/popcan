# fleet

The device manager of `popcan server`. It keeps the `devices` table (migration `00010_devices.sql`), drives a `devices.Provider` and holds the connections to each running device's sidecar.

## Guarantees

- A device row is written only after its spec passed `devices.Spec.Validate`; ids are `d` plus 10 random base32 letters and every device gets its own random sidecar token (`pcs_` prefix). The token is never logged or returned by the API.
- At most 64 devices (`devices.ErrLimit`). Unknown or malformed ids return `devices.ErrNotFound` before the provider is asked.
- `state` in the table is the desired state (`running` or `stopped`). `Run` starts devices whose desired state is `running` and that the provider reports stopped, then reconciles every 10 s and on every provider event.
- A row whose container is gone reports state `missing`; deleting it still works.
- Per running device: one dedicated events connection, reconnected with exponential backoff from 0.5 s to 30 s, and a pool of request connections bounded by `PoolLimits.Open` (default 8) with up to `PoolLimits.Idle` (default 4) kept idle. `Acquire` waits for a free slot until its context ends and then returns `ErrBusy`. A connection that failed is closed instead of returned to the pool.
- Events fan out to at most 32 subscribers per device, each with a buffer of `PoolLimits.EventsBuf` (default 64); a full subscriber loses events, it never blocks the others. `Subscribe` returns only once the events connection is up (up to 20 s).
- `Stop`, `Delete` and a vanished container close the device's connections and subscriber channels.
- `Counts` (total from the table, running from the last provider listing) feeds the shell status.
- `Device.Connected` and `Device.Features` come from the events connection's hello; callers gate optional device features on them.

## Tests

`go test ./internal/fleet/` runs against `devices/fake` and an in-memory store: lifecycle, invalid input, missing containers, snapshots, pool bounds and reuse, event fan-out with a slow subscriber, uploads and resuming desired state.
