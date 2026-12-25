# devices/fake

An in-process implementation of the `devices` contract for tests and for `popcan server` with the setting `devices.provider = fake` (no Docker needed).

- Each running device is a `deviceapitest` server behind a real `sidecar.Server` on `127.0.0.1:<random port>`, so the server talks to it exactly as to a Docker device: bearer token, WebSocket tunnels, uploads. `/v1/net` validates and remembers the config and block list hashes and reports them in the state; no traffic is handled.
- The device's state (apps, packages, notifications, settings) survives stop and start; snapshots copy it and restore puts it back. Displays the server created are kept like the rest of the state.
- At most 64 devices and 32 snapshots per device (`ErrLimit`). Events go to bounded subscriber channels (64) and are dropped when full.
- `SetCA` gives each device its CA as Docker's `POPCAN_CA_CERTS` would: from the next start `ca.list` shows it with source `boot`, so capture by default (DECISIONS 117) can be tried without Docker.
- `Device(id)` returns the running fake device for scripting in tests. `Close` stops every device.
- `OnPullImage` stands in for the download of `PullImage`: it tells the progress and may fail.
- `DiskUsage` lists every device with its `SetDataUsage` bytes (1 GiB by default) as data and that much again per snapshot; images are `DefaultImageUsage` (device 3 GiB, server 150 MiB) until `SetImageUsage`.
