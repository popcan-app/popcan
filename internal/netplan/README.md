# netplan

Pure compiler and evaluator of the phone's network plan (DECISIONS 53).
No I/O, no clock: the caller passes `Input.Now` and the generation. Time zones come from the embedded `time/tzdata`.

## Data plane

```
app socket ─ kernel (popcan-net) ─┬ direct apps (keep UDP) ───────────────────────────────── internet
                                  │   └ their DNS (net.dns.set) → sidecar :7311 ─ block lists ─ the same Decide(uid, name)
                                  ├ route "popcan" (no udp: other UDP rejected)
                                  │   ├ tcp → sidecar :7310 ─ guard ─ Decide ─┬ direct ──── internet
                                  │   │                                       ├ block (RST)
                                  │   │                                       └ exit id ─ CONNECT ip:port ─ server :7320 ─ exits.Pool (WireGuard) ─ internet
                                  │   └ DNS (UDP/TCP 53) → sidecar :7313 ─ block lists ─ Decide(uid, name) ─ owner's resolver, exit DNS or REFUSED
                                  └ mitm ports 80/443 → sidecar :7312 ─ decrypt? ─ guard ─ same Decide for the upstream
```

Ports are fixed defaults in `netplan`: 7310 tcp, 7311 steering DNS, 7312 mitm, 7313 route DNS on the device's loopback
(`127.0.0.1` and `[::1]`); the four listener ports and the sidecar's API port (7300) are in `net.isolation.set`. 7320 is
the egress listener on the server's management-network address, not a device port.

- The device sends direct apps' lookups to 7311 and routed apps' traffic to 7310, 7312 and 7313 (device DECISIONS 64),
  but the port is no proof of who asks: the sidecar decides by uid on each of them (`netdata`, DECISIONS 375). Root and
  the system are sent to 7311 only with the owner's "filter system lookups too" (`all`).
- An app is routed when it may leave non-direct at all (DECISIONS 53): its own exit, the default, any rule that could
  match it, `block` and removed exits included. Routed apps lose UDP other than DNS until UDP over an exit exists.

## Compile

`Compile(Input) (Plan, error)` turns the server's state (DNS settings, safety, rules, exits, per-app exit
choices — per package or per profile `pkg@<user>` — decrypt policies with consent, whether every other app is captured (`Input.Capture`), open windows, pinned hosts, the phone's uid map, its CA, its egress address and
token, the subnets the sidecar must never dial, the sidecar's API port, block list hashes and the device's features)
into:

- the device calls: one route `popcan` (`tcp` 7310, `dns` 7313, never `udp`), the MITM listener (7312, ports 80 and
  443), the default route, one `net.apps.set` choice per uid (package, `uid`, route, `mitm`, `decrypt`), with the device
  feature `pendingChoices` (`Features.PendingChoices`) a `popcan` choice without `uid` for every protected package that
  has no uid yet (`Pending`, `Stored` true),
  `net.dns.set` (port 7311, `all` from the owner's switch; `Plan.DNS` is nil, meaning "do not call", unless the device
  has the `dnsSteering` feature and `available.dns`), the isolation ports (the four listeners and the API port), the CA
  to add and the windows to open (none without `mitmWindows`, and none for a package that has no uid yet);
- the sidecar config `Sidecar`, which the server sends with `PUT /v1/net`.

With `Input.Capture` every package without a policy of its own is decrypted `always`: its `net.apps.set` choice has
`mitm` and `decrypt:"always"`, and the sidecar config carries `Mitm.Default: "always"` and `Mitm.Never`, the packages
whose own policy is `never` or lacks consent, so the owner's choice wins in the sidecar too. Both fields are omitted
without capture, and the CA goes out whenever something is decrypted. When the `never` list would exceed
`MaxAppExits` the device falls back to no default rather than drop an owner's choice. A task window of a package
without a policy of its own is left out unless capture is on, since nothing would decrypt it.

Guarantees:

- Deterministic: equal input gives byte-equal `Encode(plan.Sidecar)` and equal device calls, whatever the order of
  slices or maps in `Input`. Duplicate policies, windows (the latest end wins) and pins are merged.
- One entry does not decide about the rest. Pins without a usable host or app are left out, and so are policies and
  windows whose app is no package; of more than `MaxPins` pins the newest stay, of more than `MaxWindows` windows those
  that end last. Leaving one out changes only what is decrypted, never where an app may go. Rules, exits and app exits
  are not dropped this way: a plan with a bad one is refused.
- Two DNS listeners. The route's `dns` port (7313) and the steering port (7311) always differ (`Validate` refuses equal
  listener ports): routed apps' lookups are sent to the first, direct apps' and the system's to the second. Both answer
  an app by its uid; only the system's lookups are told apart by the port.
- No UDP for any app that may leave non-direct. An app stays direct in the kernel only when its own exit (or the
  global default when it has none) is `direct` for every package of its uid and no enabled rule with another exit could
  match it: a rule can match unless one of its `app` conditions excludes the app; `domain`,
  `net` and `time` conditions never exclude. `block` and removed exits count as non-direct. Every other app goes to
  `popcan`, whose missing `udp` makes the device reject its non-DNS UDP (QUIC falls back to TCP, UDP-only calls fail),
  so nothing it sends leaves from the server's real address outside the sidecar's decision. Unsteered apps keep UDP.
- The phone's own app (`deviceapi.SystemApp`) is planned `direct` and undecrypted in every profile, whatever the rules say:
  the phone never steers it, and `net.state` says so (DECISIONS 407).
- Fresh installs are steered. The default route is `popcan` when an app with no own choice could leave, or when any
  package with a non-direct own exit or a non-direct `app` rule has no uid yet: the device gives a fresh install the
  default until the next compile, and every installed app already has its own choice, so this costs installed apps
  nothing. With `PendingChoices` a missing protected package does not
  route the default: it gets a stored `popcan` choice in `Pending` (names that cannot be packages are skipped), which the
  device applies from the app's first packet. A name the device cannot store (a segment after the first that starts
  with a digit, which the device's package check refuses, or a profile-qualified target) is left out of `Pending` and routes the default instead. When the installed and missing choices together pass the device's 4096
  stored choices, the plan is compiled as without the feature (`Stored` false).
- A missing package never routes installed shared uids: an uninstalled app with a saved exit, or a rule naming an app the
  device never had, leaves unrelated shared-uid apps their UDP. A package that joins a shared uid follows that uid's choice
  until its `net.uids` event recompiles; a device with `pendingChoices` closes that gap with the package's stored choice
  (DECISIONS 53).
- The CA certificate and key are in the config only while some app has decryption consent or an open window; windows
  are clamped to 30 minutes (the device's cap).
- The compiled config always passes `Validate`; an input that cannot (bad device id, location, egress address or token,
  invalid rules) is refused with `ErrConfig`.

## Sidecar config

`Decode` reads at most `MaxConfig` (1 MiB), refuses unknown fields, trailing data and any other `Version`, and runs
`Validate`: four distinct listener ports, a location of at most 64 bytes that `time.LoadLocation` knows, a unicast,
non-loopback IP literal egress address, a 32 to 128 character token, at most 4096 uids (`user*100000+app`, `user` 0–999, `app` 10000–29999) with valid package
names and no package under two uids of the same user, rules that `routing.Check` accepts, exit ids that are not `direct` or `block`, no
duplicate app exits, decrypt policies, windows or pins (supporting `pkg` or `pkg@<user>`), at most 64 masked guard prefixes, DNS upstreams (`system`,
`plain` IP, `dot` IP with a server name, `doh` https URL without user info), at most the three known block lists by
SHA-256, and a CA certificate (with CA basic constraints) and matching key up to 16 KiB each, required exactly when
something is to be decrypted. `Encode` validates before it marshals.

`String`, `GoString` and `LogValue` print only the generation, never the CA key or the egress token. The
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
  sandbox uid (`uid%100000` in 20000-29999) the packages of uid − 10000. Per-profile UIDs resolve `pkg@<user>` and fall back to `pkg`.
- A uid with no packages (not in the map, system uids, -1 when the owner lookup failed) gives `block` with source `uid`
  and reason `uid-unknown` while any app-specific policy (a non-direct own exit or an enabled non-direct `app` rule)
  exists: it may be a fresh install or reinstall that policy is for. Without one it is decided as an app with no
  packages.
- The first enabled rule that matches any package wins (`Index`, `Rule`, source `rule`); then the app's own exit (source
  `app`), the most restrictive over the uid's packages (`block`, then an exit by id, then `direct`; a package with no
  own exit counts as the rules' default, source `default`); then `direct`.
- System apps that fetch what other apps name (`com.android.providers.downloads` with its shared uid, for
  `DownloadManager`, and `com.android.systemui`) follow the strictest decision of any app for the same connection
  (`fetchers.go`, DECISIONS 396): their own, that of an app without a word of its own, and that of every app the rules or
  the app exits name, installed or not, in any profile. `block` comes before an exit and an exit before `direct`; two
  different exits give `block`. With the device's `downloadsByApp` a download arrives with the uid of the app that asked, and
  that app's rules decide it. `Strict` holds when any of them has it. The reason is `strictest-app` or `several-exits`
  when another app decided. `Index.Downloads` says for the owner whether downloads wait or are refused, why, and which
  apps keep them.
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
`NetState` (`State{Generation, Listeners, Blocklists, Egress, Guard, Policy, UIDs}`; generation 0 after a restart, when
the sidecar holds no config and every steered lookup and connection fails closed until the next push; `Egress` and
`Guard` are those of the config it holds, `Policy` and `UIDs` the digests from `Sidecar.Prints`) and `NetEvents` (calls `fn` for each decoded
`traffic.Event` until the context ends or the stream breaks).

`Sidecar.Prints()` gives two SHA-256 digests: of the policy (kill switch, rules, app exits, exits) and of the uid
map. They survive `Encode` and `Decode` unchanged and ignore the generation, listeners, egress, guard, DNS and decryption,
so the server can tell whether a sidecar already holds the rules it wants.

`Sidecar.ExitsWithoutDNS()` lists the enabled exits this device can use for which no DNS server is reachable.

`Input.LAN` (the server's LAN subnets) joins the sidecar's `Guard` and becomes `Plan.LAN`, at most `MaxLAN` (32) masked, sorted prefixes for `net.isolation.set` `subnets`. The device refuses an IPv6 prefix wider than /16, so such a one (`fc00::/7`) stays in the guard alone; the phone's networks carry no IPv6.

`IsolationPorts(apiPort)` is the sorted list the server registers with `net.isolation.set`: the sidecar's API port and
the four listener ports.

## Limits

Rules 200, conditions per rule 8, exits 32, uids 4096, app exits 1024, guard prefixes 64, DNS upstreams 8, allow list
500, block lists 3 (500000 domains each), config 1 MiB, block list 32 MiB, event line 1 MiB, event queue 4096, DNS cache
65536 (per uid and address), owner cache 4096, egress connections 1024 (256 per device), egress request head 8 KiB,
windows 30 minutes (device cap, clamped in `Compile`), DNS statistics 20000 domains per device and day for seven days,
DNS log 2000 per device in memory.

## Strict apps

An app entry may be strict (declared exits, DECISIONS 150): when its exit is not up, its traffic is refused and never falls back to the direct route, also with the kill switch off and also when a rule chose that exit. A rule that says `direct` is the owner's word and stands.
