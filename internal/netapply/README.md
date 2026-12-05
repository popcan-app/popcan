# netapply

The control plane of the Internet page (DECISIONS 53, the data plane in [internal/netplan](../netplan/README.md)): for each
device it builds `netplan.Input` from `internal/network`, the device's cached `net.uids`, its `hello` features and
`net.state.available`, compiles it with `netplan.Compile`, pushes the sidecar config and calls the device.

## Apply

`Applier.Apply(ctx, device)`:

1. refuses devices that are not connected (`ErrNotConnected`) and records `unsupported` for devices without `net`;
2. loads `net.uids`, `net.state.available` and, with feature `isolation`, the container subnets from
   `net.isolation.state` once per connection (afterwards kept current from `net.uids` and `net.changed` events; a
   `net.uids` event that arrives while the snapshot is in flight makes the next apply load again);
3. builds the sidecar's guard from those subnets (the devices bridge, the uplink and every management network the
   container has, with their gateways) plus `Options.Guard` (the server's own subnet holding the egress address) and
   refuses to push without any guard prefix or with more than `netplan.MaxGuard` (`ErrNoGuard`, code `guard`), so a
   routed app can never reach other devices or the management network through the sidecar;
4. compiles; when the compiled plan (generation aside) equals the last one applied without error it returns without a
   single sidecar or device call (idempotent);
5. reads `NetState` from the sidecar, pushes every block list the config names and the sidecar lacks (by SHA-256, from
   `Options.Blocklists`; a saved list that cannot be opened is left out of the config with the warning
   `blocklist-unavailable`, and the plan is not remembered so the next change applies again), then `PutNet` with the next generation (past the sidecar's own; one retry after `ErrStale`);
6. calls the device in this order: `net.isolation.set` (feature `isolation`), `ca.add` (feature `caCerts`, only when
   the CA is needed and `ca.list` lacks its SHA-256), `net.routes.set`, `net.default.set`, `net.apps.set` in chunks of
   1024, `net.dns.set` (only when the plan carries it, which needs `dnsSteering` and `available.dns`),
   `net.mitm.window` (feature `mitmWindows` only);
7. records the applied generation, an error code without content (`sidecar`, `egress`, `guard`, `compile`, `blocklist`,
   `unsupported`, `<method>:<device code>`) and the warnings (`no-dns-steering`, `routed-lookups-direct`,
   `udp-blocked-for-routed`, `blocklist-unavailable`) in `device_net`.

A `Force` (sidecar restart, availability change, reconnect) that lands while an apply runs is never lost: the apply
remembers its plan only when no force happened since it started.

A failed push never reaches the device calls, so no app is steered to a sidecar without a config. Without an egress
address (`Options.Egress`) or a sidecar client (`Options.Sidecar`) nothing is pushed and the error is recorded.

Applies of one device are serialized and coalesced (a change during an apply runs one more apply afterwards); at most
four devices apply at once. Failures are retried with backoff, at most every 30 s, and on the next change.

## Run

`Run(ctx)` scans the fleet every 10 s, subscribes to each connected device with `net` (a new connection forgets the
cached uids, CA and plan, so the next apply is full), applies on `network` changes (`Watch`), on `net.uids` events, on
`net.changed` when `available` changed, on `device.ready` and `net.helper` `connected:true` (treated as a reconnect)
and on reconnects the scan sees, polls `NetState` every 30 s and each time a `NetEvents` stream is (re)opened
(generation 0 or a generation other than the applied one forces a full push), reads `NetEvents` per device (flows into the flow ring and the traffic counters, DNS queries into the DNS
statistics and log, TLS alerts into pinning evidence, a `config` health event that is down or at generation 0 forces
a push, and a TLS alert that pins a host recompiles), applies the exit pool (`Options.Pool.Apply` with `network.ExitSpecs`) on global changes and flushes the
statistics every 30 s. Kicks are coalesced into a set of pending devices plus a global flag (at most 4096 pending
devices, beyond that the kick becomes global), so no change is ever dropped.

## Dry runs

`Test(ctx, device, conn)` and `Steered(ctx, device, package)` compile the device's plan now, with a placeholder egress
address and token when the real ones are unknown, and evaluate `netplan.Index.Decide` / `MayLeaveDirect` on it: the
route test works before the device ever connected and agrees with the data plane. Dry runs create no records.

`Health` and `Probe` pass through to the exit pool (`ErrNoPool` without one).
