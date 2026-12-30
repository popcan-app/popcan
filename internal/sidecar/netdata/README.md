# netdata

The sidecar's data plane (DECISIONS 53, the data plane in [internal/netplan](../../netplan/README.md)): the listeners a device
steers its apps to, deciding each connection and lookup with `netplan.Index` from the config the server pushes.

`New(Options)` builds a `Plane` that holds no config. With `Options.Listen` it binds those ports at once, so no app can
take them before the first config; until one arrives every TCP and MITM connection is reset and every lookup answered
REFUSED. `Apply(netplan.Sidecar)` validates the config, swaps it in whole and, when its listener ports differ from the
bound ones, restarts the listeners on the config's ports (closing every connection of the old ones first, and never
waiting for them while holding the plane's lock). A socket whose bind failed is retried on every later `Apply` and
every 10 s without releasing the ones already bound; `Close` closes every open connection and returns;
`PutBlocklist` stores a pushed list after checking its SHA-256 and its normalized form (`blocklist.Decode`); a name matches a list when it or any parent domain is on it; `State` is what `GET /v1/net/state` answers. Everything
is in memory: after a restart the plane holds no config and the device's covered lookups and steered connections fail closed until the server pushes again.

## Listeners

Separate sockets on `127.0.0.1` and `[::1]` (`tcp4`/`udp4` and `tcp6`/`udp6`, so the IPv6 socket is `IPV6_V6ONLY` and
`SO_ORIGINAL_DST` keeps working); a missing `[::1]` is tolerated (and bound once it
appears), a failed IPv4 bind or an IPv6 port someone else holds is reported as an unhealthy part.

- **tcp** (`Listeners.TCP`, 7310): routed apps' TCP. Original destination (`SO_ORIGINAL_DST` / `IP6T_SO_ORIGINAL_DST`),
  owner uid, a sniff of at most 16 KiB for at most 256 ms (TLS SNI through `traffic.ParseClientHello`, HTTP `Host`
  through `traffic.HTTPHost`), else the name a DNS listener answered to that uid for that address, then
  `Decide`. The bytes read while sniffing are replayed to the upstream.
- **dns** (`Listeners.DNS`, 7311): the steering listener, where the device sends direct apps' lookups (and those of root
  and the system with `all`): block lists and allow list, then the same decision and answer as dns-route. Only a system
  uid (app id below 10000) is not decided here: it gets the owner's resolver, since it reaches this port only by the
  owner's switch.
- **dns-route** (`Listeners.RouteDNS`, 7313): routed apps' lookups: block lists, then `Decide(uid, name)`: `block`
  (and `uid-unknown`) answers REFUSED; `direct` uses the owner's resolver. A lookup decided to an exit never leaves the
  device directly: with `vpnDns` and exit DNS servers it asks them, otherwise the owner's `plain` and `dot` upstreams
  (IP literals), always with DNS over TCP (DoT for `dot`) through egress on that exit; with no such upstream (only
  `system` or `doh`) it answers SERVFAIL. A refused exit follows `AfterRefusal`: REFUSED, or the owner's resolver only
  for `exit-unknown`, `exit-down` and `exit-missing` with the kill switch off; any other failure answers SERVFAIL and
  never falls back. AAAA questions decided to an exit get an
  empty answer (the config does not say which exits carry IPv6). Answers fill the per-uid name cache (65536 entries,
  TTL clamped to 30 s - 1 h).
- **mitm** (`Listeners.Mitm`, 7312): ports 80 and 443 of apps with `mitm`, through `internal/mitm.Proxy`, one proxy per
  connection so its hooks know the connection's uid and name, which comes from the same sniff as the tcp listener (so
  plain HTTP `Host` matches domain rules) or the name cache. It decrypts only when every package of the uid has a
  decrypt policy, or none of its own while `Mitm.Default` is `always` and it is not in `Mitm.Never`, the host is not pinned (pushed pins and two strikes in ten minutes: client TLS alerts, silent closes right after the handshake or servers that refuse our connection, DECISIONS 257; `Apply` drops a local pin once the pushed plan stops listing it, or when it is a minute old and was never pushed) and each package is
  `always` or `task` with a window whose `Until` is still ahead; otherwise it splices. The upstream follows the same
  `Decide`, guard and egress path as the tcp listener. The CA key comes only in the pushed config and lives only in
  memory.

- **replay** (no listener; `Plane.Replay`, `POST /v1/net/replay`, DECISIONS 123): a `GET` or `HEAD` the server took
  from an app's decrypted flow, sent as that app: only when the uid still belongs to the package and the plane would
  decrypt that app and host now (so a Never, a pin or a closed window refuses it), through `connect` with the app's uid,
  the flow's address and host, so the exit, rules, guard and kill switch are the app's own, then `mitm.Replay`. At most
  4 at once and one of the uid's connection slots each, 30 s in all. The flow (reason `<route>:replay`, `Replay` set,
  error `blocked` when the route or a guard blocks it, `dial` when the exit cannot connect) is returned to the server,
  not emitted.

## Guarantees

- **Guard.** A routed or MITM connection to an address `Sidecar.Guarded` refuses (loopback, unspecified, multicast,
  link-local including `169.254.169.254`, the egress address, every guard prefix, IPv4-mapped forms) or to one of the
  sidecar's own interface addresses is reset before anything is dialled, whatever exit was chosen.
- **Owner.** sock_diag (`NETLINK_INET_DIAG`): TCP by the exact tuple, UDP by a dump matched on the asking socket's
  address and port (both families, so dual-stack sockets are found, without sockets that are IPv6 only for an IPv4 asker), where sockets of different uids on one port mean no owner; `/proc/net/{tcp,udp}{,6}` as the fallback. The
  overflow uid 65534, sockets their app already closed (the kernel names root and no inode for them), connections without
  an original destination and failures are misses and decide as uid -1, which `Decide` blocks while any app-specific
  policy exists. Nothing is cached: a client port can be reused by another uid as soon as a connection closes.
- **The app decides, not the port.** Which listener a lookup or a connection arrives at never changes where it goes: the
  uid is looked up for every query (each one of a DNS-over-TCP connection too) and for every connection, on all four
  ports, UDP and TCP alike. A lookup whose uid is unknown is refused on both DNS ports while any app-specific policy
  exists, also one of an app installed a moment ago, until the next config names it. Two things belong to a port: the
  system's lookups at 7311, and decryption, so a connection of an app with a decrypt policy that arrives at 7310 is
  passed on undecrypted by the same rules.
- **Kill switch.** Egress refusals map through `Index.AfterRefusal`: only `exit-unknown`, `exit-down` and a missing exit
  go direct, and only with the kill switch off. An unreachable egress listener, `exit-denied` (this
  device may not use the exit, as while a new config is on its way), `token`, `dial-failed`, `busy`, `bad-request` and unknown reasons block. Block is a TCP reset (linger 0), on the TCP and the MITM listener
  alike, decrypted or not; so is a target that cannot be dialled.
- **Policy changes reach open connections.** After every `Apply` each open TCP and MITM connection is decided again
  (same uid, address and name, the current time) and reset when its path no longer stands: another exit, `block`, a
  newly guarded address, or a direct fallback the kill switch now forbids. While an enabled rule has a `time` condition
  the same check runs every 10 s, so a connection opened before the rule's window does not outlive its start. Connections whose path is the same are not
  touched. One still being dialled during an `Apply` is checked against the new config before any of the app's bytes
  are sent (reason `policy-changed`). A lookup already in flight finishes under the config it started with, except that
  one whose exit refused it asks the config of that moment before it goes direct: it is refused when the kill switch came on,
  the app became strict or got another exit meanwhile. A decrypted connection is also reset once the owner no longer lets
  Popcan read one of its apps (Never, or the default off for an app without a choice), so the app opens it again and it passes through; the end of a window or
  a new pin leaves it as it is. Connections an app opened before the device steered it
  never pass through the sidecar: they keep their direct path until they close or the device ends them.
- **Egress.** One `CONNECT ip:port` per connection to `Egress.Addr`, always an IP literal, with
  `Proxy-Authorization: Bearer` and `Popcan-Exit`; the reply head is capped at 8 KiB and 10 s.
- **No UDP besides DNS** reaches the plane: the device rejects routed apps' other UDP.
- **Events.** A `flow` per connection (exit taken, rule, reason, sizes), a `dns` per answered query (uid -1 when the
  owner is unknown), `alert` for client TLS alerts and, with `closed`, for clients that closed a decrypted connection right after the handshake without a byte or, with `upstream`, for servers that refused ours, `miss` counts (owner, uid, host) flushed every 10 s (at most 1024
  keys), and `health` for `config` (with `blocklist-missing` while a named list has not been pushed), `tcp`, `dns`,
  `dns-route`, `mitm` and `egress` on every change. Every `Apply` also reports the four listeners, just before
  `config` and with the new generation, so the server learns of a port it could not bind whenever it connects.
- **Limits.** 768 concurrent connections across listeners, at most 256 of one uid (an unknown owner counts as one uid;
  over it the connection is reset and reported as a `busy` flow), 48 decrypted at once (more are spliced, reason
  `busy`), 16 KiB pooled buffers for copying, 16 owner lookups at once (each may hold a thread), 256 UDP queries in flight (more are dropped), UDP queries
  of at most 512 bytes and TCP ones of at most 64 KiB, 64 queries per DNS-over-TCP connection with a 10 s idle limit,
  splices of the tcp listener closed after 5 minutes without a byte in either direction, block lists of at most 32 MiB and 500000 domains.

Untrusted bytes (app traffic, DNS messages from apps and upstreams) are parsed only through `internal/traffic`. What
this package reads itself (the pushed config, netlink replies and `/proc`; lists go through `internal/blocklist`) comes from the server or the
kernel; its decoders still have caps and fuzz targets (`FuzzBlocklist`, `FuzzProcOwner`, `FuzzDiagParse`).

## Platform

`OriginalDst` and sock_diag are Linux-only (`_linux.go`); elsewhere they report misses so the package builds and its
tests (fakes for owners, original destination and dialing) run everywhere.
