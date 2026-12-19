# devices

The provider contract (MOD-1): how Popcan creates, runs and removes devices and their snapshots. Interfaces, types, errors and pure validation only; implementations are `devices/docker` (Docker Engine API) and `devices/fake` (in process). The conformance suite is `devices/devicestest`.

## What an implementation must do

- `Create` validates the whole `Spec` first (`Spec.Validate`) and fails with `ErrInvalid` without creating anything; an id in use is `ErrExists`. A new device is `stopped`.
- Ids are `[a-z][a-z0-9]{1,31}`. Names are 1 to 64 characters without control or bidi characters. `Kind` is `phone` or `tablet`. `Resources` are CPU in millicores and memory in MiB (0 means unlimited, else at least 1024).
- Identity keys are the device image's `POPCAN_<KEY>` list (device README "Identity"); unknown keys stop a boot there, so they are refused here. Codename keys take `[A-Za-z0-9._-]`, MAC keys `02:00:00:12:34:56`, every value at most 128 bytes without control characters. `IdentityEnv` renders them sorted.
- `SidecarToken` (at least 32 characters) is the bearer token the device's sidecar requires; the provider hands it to the sidecar and never logs it. `Device.Endpoint` is the sidecar's base URL once the device runs.
- `Start` and `Stop` are idempotent. Snapshots copy the device's data and are taken and restored only while it is stopped (`ErrState`). `Delete` removes the device, its data and its snapshots.
- Unknown ids are `ErrNotFound` (malformed ones may be `ErrInvalid`) on every method. A provider that cannot reach its backend returns `ErrUnavailable`.
- A provider may also implement `ImageUpdater`, `StorageReader`, `DiskReader` and `SidecarUpdater`. `DiskReader.DiskUsage` tells what its devices and Popcan's images take on the engine's disk: per device id (sorted, at most 64) the bytes of its data, its snapshots and its containers' writable layers; per image role (`device`, `server`, `agents`, in that order, each at most once) the bytes of Popcan's images with every shared layer counted once, for the first role that uses it. The answer must pass `DiskUsage.Valid`; a provider that cannot measure returns `ErrUnavailable`. `PullSidecar` fetches the wanted sidecar image without touching any device; `UpdateSidecar` never pulls and replaces the sidecar of a running device when it is not the current one and reports whether it did; the device itself keeps running with the same token, a device that is not fully running is left alone, and an unavailable replacement leaves the old sidecar running.
- `Events` streams state changes as hints; consumers call `Get` for the truth. The channel is bounded and closes with the context.
- Errors are only the sentinels of this package; no third-party error is wrapped with `%w` (MOD-6), and messages carry no content (SEC-3).
