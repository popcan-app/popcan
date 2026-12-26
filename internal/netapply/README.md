# netapply

The control plane of the Internet page (DECISIONS 53, the data plane in [internal/netplan](../netplan/README.md)): for the
phone it builds `netplan.Input` from `internal/network`, its cached `net.uids`, its `hello` features and
`net.state.available`, compiles it with `netplan.Compile`, pushes the sidecar config and calls the device.

## Apply

`Applier.Apply(ctx)`:

1. refuses devices that are not connected (`ErrNotConnected`) and records `unsupported` for devices without `net`;
2. loads `net.uids`, `net.state.available`, with feature `caCerts` the device's CAs (`ca.list`, best effort: a `boot`
   entry with the CA's SHA-256 tells `network.NoteSystemCA` that the device trusts it as a system CA, which capture by
   default needs, DECISIONS 117; a device without `caCerts` is noted as unable to trust one, state `unsupported`) and, with feature `isolation`, the container subnets from
   `net.isolation.state` once per connection (afterwards kept current from `net.uids` and `net.changed` events; a
   `net.uids` event that arrives while the snapshot is in flight makes the next apply load again);
3. builds the sidecar's guard from those subnets (the devices bridge, the uplink and every management network the
   container has, with their gateways, and the extra subnets it still refuses) plus `Options.Guard` (the server's own
   subnet holding the egress address) and the LAN (`routing.Safety.LANPrefixes` over `Options.LAN`, the detected
   subnets; DECISIONS 74) and
   refuses to push without any guard prefix or with more than `netplan.MaxGuard` (`ErrNoGuard`, code `guard`), so a
   routed app can never reach other devices or the management network through the sidecar;
4. compiles; when the compiled plan (generation aside) equals the last one applied without error it returns without a
   single sidecar or device call (idempotent);
5. tightens the device before anything that can fail or take long (Protection first below);
6. reads `NetState` from the sidecar and `PutNet`s the config with the next generation (past the sidecar's own; one
   retry after `ErrStale`), naming for each block list the version the sidecar already has, or none;
7. calls the device in this order: `net.isolation.set` (feature `isolation`; with `isolationSubnets` also `subnets`,
   the LAN, an empty list when it is off; a subnet the device held and no longer gets makes the next apply read
   `net.isolation.state` again and push the smaller guard), `ca.add` (feature `caCerts`, only when
   the CA is needed and `ca.list` lacks its SHA-256), `net.routes.set`, the default and the apps (below), `net.dns.set` (only when the plan carries it, which needs `dnsSteering` and `available.dns`),
   `net.mitm.window` (feature `mitmWindows` only). `net.default.set` comes before `net.apps.set` when the default is
   `popcan` and after every `net.apps.set` when it is `direct`; the choices go in chunks of 500 (the device's limit), the
   steered ones first. So no app that may leave non-direct is direct after any single call, also when a later call fails.
   With feature `pendingChoices` (Stored choices below) the order is: the `popcan` default, removals of stale `direct`
   stored choices of missing packages, the `popcan` choices of missing protected packages, the installed apps' choices,
   removals of stale routed stored choices, the `direct` default.
   A failed device call makes the next apply load `net.uids` again. An app of a clone profile is named with its `user`
   everywhere, as is a window for it;
8. uploads the block lists the sidecar lacks (by SHA-256, from `Options.Blocklists`) after the device calls, outside the
   four apply slots (at most four uploads at once), and `PutNet`s the config again with them. A change that arrives
   meanwhile cancels the upload, or its wait for a free upload slot, so a hanging sidecar never holds back the next rule. A list that cannot be opened or
   uploaded keeps the version the sidecar has, with the warning `blocklist-unavailable`, and the plan is not remembered so
   the next change applies again; a failed upload is also the error `blocklist` and is retried;
9. records the applied generation, an error code without content (`sidecar`, `egress`, `guard`, `compile`, `blocklist`,
   `unsupported`, `<method>:<device code>`, `listener:<part>`) and the warnings (`no-dns-steering`, `routed-lookups-direct`,
   `udp-blocked-for-routed`, `blocklist-unavailable`, `exit-no-dns`) in `device_net`.

Before a plan counts as applied, `net.state` is read once more and compared with it: `net.state:rules` when the phone's
kernel has not taken the rules, `net.state:apps` when an app is on another route than planned, `net.state:default` for the
default and `net.state:newApps` when everything is direct and the phone still refuses new apps. All are retried.

`Status.Generation` is ahead of `Status.Applied` from the moment something is saved, the phone reconnects or the server
starts until a plan that has it is applied, so equal numbers without an error mean that the phone follows what is saved.
`Status.Downloads` says why downloads do not go on (DECISIONS 396): `waiting` when the phone holds the downloads provider
(`held` of `net.state` and `net.changed`, feature `netHeld`), `refused` when the rules do. A phone with `downloadsByApp`
sends each download as the app that asked, so it has no `Downloads`: the rules of that app decide, as for its other connections.

A download that was refused waits longer after each try, and the phone cannot see that a block behind the route ended. So
after each plan and every 5 s `resume` compares which apps on the route may go nowhere, by the rules of now and the exits
that are lost, and calls `net.downloads.retry` (feature `downloadsRetry`) for those that may again, at most once a minute
for an app, because Android gives a download five tries. An app that becomes direct is the phone's own to start. A block of
one site is not seen, since the phone does not say where a download goes.

A `Force` (sidecar restart, availability change, reconnect) that lands while an apply runs is never lost: the apply
remembers its plan only when no force happened since it started.

A sidecar listener that is down (`tcp`, `dns-route`, `dns` or `mitm`, from its health events, which the sidecar
repeats after every config) is an apply error `listener:<part>`: the plan is applied, the apps stay steered
(their connections fail closed) and the apply is retried until the listener is back. An exit's health is not one.

`exit-no-dns` warns that an enabled exit this device can use has no resolver it can reach: "Use the VPN's DNS" is off or
the exit names no DNS server, and the owner's upstreams hold no `plain` or `dot` one.

A failed apply is a warning in the log, except the first six tries while the phone starts, and a sidecar that cannot be
reached while Popcan replaces it (`fleet.Device.Replacing`): it closes its listener before the phone's open connection
ends, and the plan is applied again after the reconnect.

Every sidecar call has a deadline (15 s, a block list 60 s; only the event stream has none) and so have the device calls
of one apply (60 s).

## Protection first

When the plan cannot be built (no egress address, an incomplete guard, `net.uids` or `net.isolation.state` failing, no
CA) or the sidecar refuses it, the new rules still reach the sidecar (`fallback`). The config is built from what is known:
the guard is the one the sidecar reports in `NetState` merged with the live part (never smaller), the egress address is
the live one, else the sidecar's, else a placeholder (exits then refuse; `block` and `direct` need none), decryption is
dropped without a CA and the uid map is empty when it cannot be read. When no guard is known at all, or that config cannot
be built or is refused, the sidecar gets a lockdown config: default `block`, no rules, the kill switch on, so every routed
app fails closed. A sidecar whose `NetState.Policy` and `NetState.UIDs` (digests of `Sidecar.Prints`) match the new
rules keeps its config unless a full degraded config can be sent, and one without a config (generation 0) is left alone,
since it refuses everything already. The apply still fails with its error code and is retried. Nothing can be sent when
`net.rules`, the exits or the app exits cannot be read, or when the sidecar does not answer at all; the device API runs
through the same sidecar.

Before the push, `tighten` reads `net.state` and sends only what makes the device stricter: the route, a `popcan` default
and the `popcan` choice of every app the plan routes that is not there yet. It also runs when the plan cannot be built
(see above), from the rules, the per-app exits and the uids alone.
Everything that loosens (a `direct` choice for a routed app, a `direct` default, removed decryption) waits for the push,
`net.isolation.set` and the CA to succeed. So a newly protected app stops being direct whether or not the sidecar answers:
without a config the sidecar refuses its connections, and its UDP is rejected. A retry sends nothing the device already has, and a device without a protected app gets no call. When the
default turns to `popcan`, apps that were direct by the default get their own `direct` choice, so they keep working.

The device keeps the choice of an uninstalled package and gives it back after a reinstall, before the default. Without
feature `pendingChoices`, a leftover `direct` choice of a package the plan protects (or of a shared uid, whose packages
are unknown) is dropped with `net.apps.clear`, the only call that reaches uninstalled packages there. The default is
`popcan` before the clear and every installed app gets its route and decryption back after it, so no protected app is
direct in between; unprotected apps are routed for that moment.

## An app the phone refuses

When the phone refuses a batch of installed apps' choices (`bad_params`, `not_found`), the batch is halved until the refused
app stands alone (at most `MaxSplits` halvings, then the rest of the batch counts as refused), and all others get theirs.
A refused app that the plan routes must not stay direct: the default becomes `popcan` and stays so, and when the phone
holds a `direct` choice of that app, the choices are cleared under that default and sent again. The sidecar then decides for
the app by its uid, and an app whose uid it does not know is blocked while the plan names apps. The remaining steps run,
the apply fails with `net.apps.set:partial`, `Status.Held` names the refused apps, and it is retried. After a restart of
the server the error is there at once, and the names with the first apply, which runs as soon as the phone answers.

## Stored choices

On a device with feature `pendingChoices` the plan carries a stored `popcan` choice (package, no uid) for every protected
package without a uid, and for the copy each clone profile the phone has may get of it, and the default is no longer `popcan` because such a package is missing (DECISIONS 53). `tighten`
and the device calls read the device's stored choices of missing packages from `net.state` and send, in order:

1. the `popcan` default when the plan has one;
2. `null` for every field of stale stored choices that are `direct` (a package the plan does not store, or a protected
   one the `popcan` default already covers): never looser, and room under the device's 4096 stored choices;
3. the stored `popcan` choices the device lacks, which also replace a looser leftover from before an uninstall (`tighten`
   sends only the route; MITM and decryption follow after the push);
4. the installed apps' choices (routed first; `tighten` sends only what tightens);
5. after the sidecar push only: `null` for stale routed stored choices of packages the plan no longer protects, then the
   `direct` default.

`net.apps.clear` is not used, except when the device's stored choices would pass its cap during the apply, or when a
stored choice of an uninstalled shared uid (which cannot be named by package) is `direct` under a `popcan` default (it
would beat the default), routed under a `direct` default or decrypted (it would keep `newApps: reject` and route a
reinstall for good), or belongs to a profile that is gone: then the default is `popcan` first, the choices are cleared and
sent again, as without the feature. When the plan has every app direct the default stays `direct` for it, after the push,
so no app loses its connections. When the
device refuses a stored batch with `net.apps.set:bad_params` (a missing package it cannot store: an installed system
package outside the app uid range, which `net.uids` never lists), `tighten` and the device calls finish the apply as
without the feature, under a `popcan` default. A plan that passes the cap
by itself is compiled as without the feature, and then a crowded device is cleared the same way. When the plan cannot be
built, the stored choices are still sent from the rules and the per-app exits, also on a device without apps whose
uid map is known. After the `direct` default
`net.state` must report `newApps: reject` while a routed choice of a missing package is stored; otherwise the default goes
back to `popcan` and the apply fails with `net.default.set:newApps`. Shared uids' stored choices cannot be named by package
and are otherwise left alone.

## Profiles

`Options.Profiles` hears when the users of the phone's uids are others than before, and with the first uid map after each
connect. The app then reads the profiles and forgets what was chosen for the copies in one that is gone (DECISIONS 407).

## Scheduling

Applies are serialized and coalesced (a change during an apply runs one more apply afterwards). Failures are retried with backoff, at most every 30 s, and on the next change.

## Run

`Run(ctx)` checks the phone every 5 s. When it runs but is not connected yet it is asked for `hello` every second and
applied as soon as it answers, without waiting for the fleet's own connection, whose retries back off to 30 s. Until that
answer its apps are direct: nothing of the server's can reach it earlier. `Run` subscribes once connected with `net` (a new connection forgets the
cached uids, CA and plan, so the next apply is full), applies on `network` changes (`Watch`), on `net.uids` events, on
`net.changed` when `available` changed, on `device.ready`, `fleet.reconnected` and `net.helper` `connected:true` (treated as a reconnect)
and on reconnects the scan sees, polls `NetState` every 30 s and each time a `NetEvents` stream is (re)opened
(generation 0 or a generation other than the applied one forces a full push), reads `NetEvents` (flows into the flow ring and the traffic counters, DNS queries into the DNS
statistics and log, TLS alerts, silent closes (`alert` with `closed`) and servers that refuse us (`upstream`) into pinning evidence, a `config` health event that is down or at generation 0 forces
a push, and an alert that pins a host recompiles), applies the exit pool (`Options.Pool.Apply` with `network.ExitSpecs`) and flushes the
statistics every 30 s. A broken event stream is reopened with backoff (1 s to 30 s, back to 1 s after a stream that
lived 30 s). Kicks are coalesced so no change is ever dropped.

## A phone on another machine

`Options.Machines` is a `machines.Lines`; without it, or with the phone on the main machine, everything is as above.

- The guard and the home network are those of the phone's machine (`Site`), as it told them last. While it never told
  them, or told only half, nothing is applied (`ErrNoGuard`): an empty guard would leave its networks open.
- The exit that is the phone's own machine is compiled to `direct`. The owner's choice stays as it is.
- Another machine as an exit resolves names at `wire.Names`, so the page of a site and its lookup leave at one place.
- While the machine is away the panel is answered from what is known and `Status.Waits` names the machine. The sidecar
  there keeps the last plan, and without the line it reaches no exit, so its routed apps have no internet, also with the
  kill switch off. An exit that is down behind a line that works follows the kill switch, as a VPN does.
- `Lines.Changed` applies everything again, without waiting for a retry.
- `Uses` names the apps that lose the internet with a machine: `exit` for those that leave there, `routed` for those of a
  phone that is there and leave elsewhere than directly. An empty id is every app without an exit of its own.

## Dry runs

`Test(ctx, conn)` and `Steered(ctx, package)` compile the phone's plan now, with a placeholder egress
address and token when the real ones are unknown, and evaluate `netplan.Index.Decide` / `MayLeaveDirect` on it: the
route test works before the phone ever connected and agrees with the data plane. Dry runs create no records.

`Health` and `Probe` pass through to the exit pool (`ErrNoPool` without one).

Known limit: a degraded apply (no uid map, or a refused `PutNet`) sends the degraded or lockdown config even when the
change only loosens an app, so routed apps that worked can be cut until the next full apply.

## LAN

`Applier.LAN` answers `net-lan`: the mode, the detected subnets, the applied ones and `Options.Container`. The detected
list (every private range when Popcan runs in a container, DECISIONS 384) comes from `Options.LAN` on every apply, so a change of the owner's setting applies at once and a change of the
host's interfaces at the next apply; `internal/app` also compares the detected list every minute and applies to every
device when it changed. Devices without `isolationSubnets` still get the LAN in the sidecar guard, which covers routed
apps only.

## Speed test

`Applier.Throughput(ctx, exit)` runs `exitspeed.Run` with `exits.Pool.Dial` bound to that exit, the exit's DNS servers
and the addresses from `Options.SpeedTest` (the settings `network.speedTestDownload` and `network.speedTestUpload`).
One test runs at a time on the server (`ErrBusy`), so two owners' windows cannot load one tunnel twice; it never dials
anything outside the exit. The tunnel's own byte counters (`Health`) include the test's traffic.

## UDP over an exit (not built)

Routed apps lose UDP other than DNS (DECISIONS 53). Carrying it needs all of: the route's `udp` port on the device,
which the device steers with TPROXY, so the sidecar needs `NET_ADMIN` (today it runs with no capability); a UDP
listener in the sidecar that finds the owner uid of each datagram's socket (sock_diag by the local address and port, as
the route DNS listener does), decides it with the same `Index.Decide`, keeps per-flow state with caps and idle timeouts,
and sends replies from the original destination (`IP_TRANSPARENT`); a datagram relay to the server (CONNECT carries a
byte stream, so either length-prefixed datagrams over one TCP connection per flow, with the head-of-line cost for QUIC,
or a second, authenticated UDP listener on the management network); `exits.Pool` gaining a datagram dial (the
WireGuard netstack has one, the OpenVPN and Tailscale kinds another stream adds would each need theirs); and fail-closed
behaviour at every step, so a down listener, relay or exit drops the datagram instead of letting the kernel send it
direct. Each part changes a trust boundary and needs tests against the real device image (TPROXY and `IP_TRANSPARENT`
cannot be faked in unit tests). Until all of that exists and is tested end to end, the route keeps no `udp` port and
the device keeps rejecting routed apps' UDP (DECISIONS 80).

## Declared networks

`declared.go` turns the `network.ts` of approved skills into choices for their apps (DECISIONS 150). A choice of the owner for the app comes first and is never changed. An app declared `offline` is blocked. A declared exit is strict: without a fitting exit the app is blocked (`block`, `wait`) or goes out directly (`direct`), whatever the kill switch says. `inspect: false` sets capture to never when the owner set nothing. Apps beyond the device's limit are left out with a warning.
