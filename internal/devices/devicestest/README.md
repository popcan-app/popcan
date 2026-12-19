# devicestest

The conformance suite of the `devices` contract (TEST-4). Every provider's tests call `devicestest.Run(t, factory)`, or `RunWith` with a longer `Timeout` and an id `Prefix` when it runs against a real Docker host (`devices/docker` under `-tags it`).

It checks creation and listing, duplicate ids, hostile specs (path ids, control characters, unknown or injected identity keys, short tokens) that must be refused without leaving anything behind, strangers (unknown or malformed ids on every method), idempotent start and stop, the running event, endpoints of running devices, snapshots refused while running, restore and delete of snapshots, resource updates and deletion taking snapshots with it. A provider that implements `DiskReader` must answer with a `DiskUsage` that passes `Valid` (or `ErrUnavailable`).
