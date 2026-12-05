# netplan

Pure compiler and evaluator of a device's network plan (DECISIONS 51, [docs/INTERNET-PLAN.md](../../docs/INTERNET-PLAN.md)).
No I/O, no clock: the caller passes `Input.Now` and the generation. Time zones come from the embedded `time/tzdata`.

## Compile

`Compile(Input) (Plan, error)` turns the server's state for one device (DNS settings, safety, rules, exits, per-app exit
choices, decrypt policies with consent, open windows, pinned hosts, the device's uid map, its CA, its egress address and
token, the subnets the sidecar must never dial, the sidecar's API port, block list hashes and the device's features)
into:

- the device calls: one route `popcan` (`tcp` 7310, `dns` 7313, never `udp`), the MITM listener (7312, ports 80 and
  443), the default route, one `net.apps.set` choice per uid (route, `mitm`, `decrypt`; a shared uid carries `uid`),
  `net.dns.set` (port 7311, `all` from the owner's switch; `Plan.DNS` is nil, meaning "do not call", unless the device
  has the `dnsSteering` feature and `available.dns`), the isolation ports (the four listeners and the API port), the CA
  to add and the windows to open (none without `mitmWindows`);
- the sidecar config `Sidecar`, which the server sends with `PUT /v1/net`.

Guarantees:

- Deterministic: equal input gives byte-equal `Encode(plan.Sidecar)` and equal device calls, whatever the order of
  slices or maps in `Input`. Duplicate policies, windows (the latest end wins) and pins are merged.
- Two DNS listeners. The route's `dns` port (7313) and the steering port (7311) always differ (`Validate` refuses equal
  listener ports): routed apps' lookups reach the first, direct apps' lookups the second, and a UDP query carries
  nothing else that tells the two apart.
- No UDP for any app that may leave non-direct. An app stays direct in the kernel only when its own exit (or the
  global default when it has none) is `direct` for every package of its uid and no enabled rule with another exit could
  match it: a rule can match unless one of its `app` or `device` conditions excludes the app or the device; `domain`,
  `net` and `time` conditions never exclude. `block` and removed exits count as non-direct. Every other app goes to
  `popcan`, whose missing `udp` makes the device reject its non-DNS UDP (QUIC falls back to TCP, UDP-only calls fail),
  so nothing it sends leaves from the server's real address outside the sidecar's decision. Unsteered apps keep UDP.
- Fresh installs are steered. The default route is `popcan` when an app with no own choice could leave, or when any
  package with a non-direct own exit or a non-direct `app` rule has no uid yet: the device gives a fresh install the
  default until the next compile, and every installed app already has its own choice, so this costs installed apps
  nothing.
- The CA certificate and key are in the config only while some app has decryption consent or an open window; windows
  are clamped to 30 minutes (the device's cap).
- The compiled config always passes `Validate`; an input that cannot (bad device id, location, egress address or token,
  invalid rules) is refused with `ErrConfig`.

## Sidecar config

`Decode` reads at most `MaxConfig` (1 MiB), refuses unknown fields, trailing data and any other `Version`, and runs
`Validate`: four distinct listener ports, a location of at most 64 bytes that `time.LoadLocation` knows, a unicast,
non-loopback IP literal egress address, a 32 to 128 character token, at most 4096 uids in 10000-29999 with valid package
names and no package under two uids, rules that `routing.Check` accepts, exit ids that are not `direct` or `block`, no
duplicate app exits, decrypt policies, windows or pins, at most 64 masked guard prefixes, DNS upstreams (`system`,
`plain` IP, `dot` IP with a server name, `doh` https URL without user info), at most the three known block lists by
SHA-256, and a CA certificate (with CA basic constraints) and matching key up to 16 KiB each, required exactly when
something is to be decrypted. `Encode` validates before it marshals.

`String`, `GoString` and `LogValue` print only the device and generation, never the CA key or the egress token. The
config travels over plain HTTP on the `popcan-devices` bridge, which only the server and the sidecars join.

`Guarded(addr)` is true for loopback, unspecified, multicast and link-local addresses (`169.254.0.0/16`, `fe80::/10`),
the egress address and every `Guard` prefix, IPv4-mapped forms included. The sidecar refuses to dial a guarded address
for a routed app (it dials as root, which the device's `popcan_guard` does not cover) and also refuses its own interface
addresses, which only it knows.

## Decide

`NewIndex(&sidecar).Decide(Conn)` is the per-connection decision of the sidecar and of the panel's route test, so the
dry run and the data plane cannot disagree. The `Sidecar` must not change after `NewIndex`; the sidecar swaps whole
indexes.

- Packages: `Conn.Packages` when set (the route test for an app not installed), else the uid map, else for an SDK
  sandbox uid (20000-29999) the packages of uid − 10000.
- A uid with no packages (not in the map, system uids, -1 when the owner lookup failed) gives `block` with source `uid`
  and reason `uid-unknown` while any app-specific policy (a non-direct own exit or an enabled non-direct `app` rule)
  exists: it may be a fresh install or reinstall that policy is for. Without one it is decided as an app with no
  packages.
- The first enabled rule that matches any package wins (`Index`, `Rule`, source `rule`); then the app's own exit (source
  `app`), the most restrictive over the uid's packages (`block`, then an exit by id, then `direct`; a package with no
  own exit counts as the rules' default, source `default`); then `direct`.
- Time conditions use `Conn.Time` in the config's `Location`, whatever zone the caller passed.
- An exit that is not enabled in the config (a removed VPN) gives `block` while the kill switch is on and `direct`
  otherwise, with reason `exit-missing`; `Wanted` keeps what was asked for.

`AfterRefusal(reason)` is what the sidecar does when egress refuses: only `exit-unknown`, `exit-down` and
`exit-missing` fall back to `direct`, and only with the kill switch off; `token`, `dial-failed`, `busy`, `bad-request`
and anything else give `block`. The same rule applies to MITM upstreams and DNS through an exit.

## Egress

The sidecar reaches an exit with `CONNECT ip:port HTTP/1.1` to `Egress.Addr`, `Proxy-Authorization: Bearer <token>`
and `Popcan-Exit: <id>`, one TCP connection per proxied connection. The target is always an IP literal (the original
destination, or the exit DNS server), so the server never resolves a name. The server answers `200` and splices, or
`400`, `403`, `502` or `503` with `Popcan-Reason` (`token`, `exit-unknown`, `exit-down`, `dial-failed`, `busy`,
`bad-request`).

## Sidecar API

`Client` is what the server's apply loop needs from a sidecar: `PutNet` (answers `Applied{Generation}` or `ErrStale`
for a generation older than the applied one), `PutBlocklist` (by `BlocklistRef`, the body checked against its SHA-256),
`NetState` (`State{Generation, Listeners, Blocklists}`; generation 0 after a restart, when the sidecar holds no config
and every steered lookup and connection fails closed until the next push) and `NetEvents` (calls `fn` for each decoded
`traffic.Event` until the context ends or the stream breaks).

`IsolationPorts(apiPort)` is the sorted list the server registers with `net.isolation.set`: the sidecar's API port and
the four listener ports.
