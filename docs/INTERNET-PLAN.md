# Internet page plan

How the Internet page (label `Pages/Internet`: views DNS, VPN and Routing) and the Apps page's "Traffic goes" become
real. Decisions are in [DECISIONS.md](DECISIONS.md) 53; the contract is in code: `internal/netplan` (config, compiler,
per-connection decision, guard, egress protocol constants, the sidecar client interface), `internal/exits` (the exit
pool, egress tokens and byte meter contracts) and the event types in `internal/traffic/events.go`. Device semantics are
those of device image `16-c92a2f4` (device DECISIONS 64).

## Data plane

```
app socket ─ kernel (popcan-net) ─┬ direct apps (keep UDP) ───────────────────────────────── internet
                                  │   └ their DNS (net.dns.set) → sidecar :7311 ─ block lists ─ owner's resolver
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

- Direct apps never reach 7310, 7312 or 7313; routed apps never reach 7311 (device DECISIONS 64). Root and the system
  reach 7311 only with the owner's "filter system lookups too" (`all`).
- An app is routed when it may leave non-direct at all (DECISIONS 53): its own exit, the default, any rule that could
  match it, `block` and removed exits included. Routed apps lose UDP other than DNS until UDP over an exit exists.

## Control plane

Per device, on device connect and on every relevant change (DNS, safety, exits added/removed/enabled, rules, app exits,
decrypt policies and consent, windows, pins, `net.uids` events; exit health does not recompile), the server:

1. builds `netplan.Input` from the database, the device's `net.uids`, `hello` features, `net.state.available` and the
   guard subnets it knows (the container subnets the device reports in `net.isolation.state`, which are the
   `popcan-devices`, uplink and management networks, plus the server's own subnet holding the egress address); without
   any guard prefix nothing is pushed;
2. runs `netplan.Compile` (pure);
3. pushes block lists the sidecar lacks (`State.Blocklists`), then `PUT /v1/net` with `plan.Sidecar`;
4. calls the device, in this order so no app is steered to a listener that is not configured yet:
   `net.isolation.set` (`plan.Isolation`), `ca.add` (`plan.CAPEM` when set, skipped when `ca.list` has its SHA-256),
   `net.routes.set` (`plan.Routes`, `plan.Mitm`), `net.default.set` (`plan.Default`), `net.apps.set` (`plan.Apps`, in
   chunks of 1024), `net.dns.set` (only when `plan.DNS` is not nil), `net.mitm.window` (`plan.MitmWindows`, empty
   without `mitmWindows`);
5. records the applied generation and any error per device (`device_net`), shown in the panel.

Every step is idempotent; a failed step leaves the generation unapplied and is retried with backoff (at most every
30 s) and on the next change. Applies for one device are serialized; different devices apply in parallel (at most 4).
The server polls `GET /v1/net/state` every 30 s and on every sidecar reconnect: generation 0 (a restarted sidecar, which
fails every steered lookup and connection closed until it has a config) triggers a full push at once.

## Stream split

Four streams, at most three agents at once (WORK-7): A, B and C run in parallel; D starts when C's operations are on
`main` and one of A, B or C has finished. Each stream owns exactly the files listed under it; anything else changes only
through the interfaces below. Rebase on `main` before every push.

Five other sessions push to `main` at the same time, and no stream edits their files:

- mail, numbers and contacts (`internal/mail*`, `internal/telephony`, `internal/contacts`, `web/src/pages/mail*`,
  `sip*`, `contacts*`);
- the popcan.app portal, news and achievements (`internal/link`, `web/src/pages/news*`, `hosting*`, `achievements*`,
  `support*`);
- settings, overview, usage and agent data (`internal/settings`, `internal/usage`, `internal/agentdata`,
  `web/src/pages/settings*`, `home*`, `usage*`, `agentdata*`);
- apps, apps data and devices (`internal/api/devicesapi`, `internal/appdata`, `internal/devices/**` except the new
  `egress.go` files below, `internal/deviceapi/methods.go`, `types.go`, `deviceapitest/server.go`,
  `web/src/pages/apps.tsx`, `devices.tsx`, `data*`).

Shared files are touched only as listed: `internal/app/app.go` and `internal/api/api.go` by one registration line each
(C); `web/src/i18n/index.ts` by one import and one map entry (D); `web/src/pages/apps.tsx` by one import and one JSX line
(D, agreed with the apps session, or handed to them); `docs/COVERAGE.md` only in the Internet rows and the two Apps exit
rows (D); `docs/PLAN.md` only in its Internet item (whoever finishes last). `web/src/api/{openapi.json,api.gen.ts}` are
regenerated with `make gen` after a rebase, never merged by hand. Migrations stay within the claimed 00090-00099.

### Stream A: sidecar data plane

Files:

- `internal/sidecar/net.go`, `net_test.go`: `PUT /v1/net` (body ≤ `netplan.MaxConfig`, `netplan.Decode`, 409 `stale`
  for a generation lower than the current one, 200 `netplan.Applied`), `PUT /v1/net/blocklists/{id}` (body ≤
  `netplan.MaxBlocklist`, `Popcan-SHA256` must match), `GET /v1/net/events` (newline `traffic.EncodeEvent`, one reader
  at a time, bounded queue of 4096 events, drops counted in a `miss` event), `GET /v1/net/state` (`netplan.State`).
- `internal/sidecar/netclient.go`, `netclient_test.go`: `*Client` implements `netplan.Client` (`PutNet`, `PutBlocklist`,
  `NetState`, `NetEvents`), with `ErrStale` for 409.
- `internal/sidecar/netdata/` (new package, one job: run the listeners):
  - `listen.go`: separate sockets on `127.0.0.1` and `[::1]` (`IPV6_V6ONLY`) for 7310, 7312 and both DNS ports (UDP and
    TCP); a v4-mapped dual-stack socket would break `SO_ORIGINAL_DST`.
  - `tcp.go`: accept on 7310, owner uid, `SO_ORIGINAL_DST` / `IP6T_SO_ORIGINAL_DST`, optional sniff of SNI or Host
    (256 ms, 16 KiB, through `traffic.ParseClientHello`), `Index.Decide`, then `Sidecar.Guarded` and the sidecar's own
    addresses refused, then direct dial, RST, or `egress.go`.
  - `owner_linux.go`: sock_diag `NETLINK_INET_DIAG` through `golang.org/x/sys/unix`, TCP by the exact tuple, UDP by the
    peer's source address and port (netd hands the query socket to the asking uid), families `AF_INET` and `AF_INET6`;
    `/proc/net/{tcp,tcp6,udp,udp6}` as the fallback; a bounded LRU of 4096. uid below 10000 is "no package"; the
    overflow uid 65534 is a miss. A miss decides as uid -1.
  - `egress.go`: CONNECT client, always to an IP literal; refusals mapped with `Index.AfterRefusal`.
  - `dnssteer.go`: the steering listener (7311): owner's resolver (plain, DoT, DoH, fallback), block lists, allow list;
    never `Decide`, never an exit.
  - `dnsroute.go`: the route listener (7313): owner lookup, block lists, `Decide(uid, name)`, then exit DNS over egress
    (`vpnDns` on and an exit chosen), the owner's resolver (`direct`), or REFUSED (`block`, `uid-unknown`, an
    unavailable exit with the kill switch on); never the direct resolver as a fallback. AAAA answers are dropped for
    exits without IPv6. IP-to-name cache keyed by (uid, address), 65536 entries with TTL.
  - `blocklist.go`: sorted suffix set built from the pushed normalized list (`internal/blocklist` format), linear-time
    lookup.
  - `mitm.go`: starts `internal/mitm.Proxy` on 7312 with the pushed CA, `Decide` and `Dial` hooks bound to the same
    index and guard; decrypts only `always` apps and `task` apps with a window until `Until`; pins seeded from the
    config.
  - `health.go`: `health` events for `tcp`, `dns`, `dns-route`, `mitm`, `config`, `egress`.
- `internal/sidecar/run.go`: start `netdata` after the first config.
- `internal/traffic/dnswire.go`, `dnswire_test.go`: DNS message parsing on `golang.org/x/net/dns/dnsmessage` (run
  `evaluate_dependency` first) for both apps' queries and upstream answers, which are all untrusted: 512 bytes UDP and
  64 KiB TCP and DoH bodies, at most one question, 64 answers; `FuzzDNSWire`.

### Stream B: server exits, egress and block lists

Files:

- `internal/exits/wireguard/` (new implementation): one userspace WireGuard device per spec on
  `golang.zx2c4.com/wireguard/tun/netstack`, `Apply`, `Dial`, `Health` from the device's IPC (`last_handshake_time`,
  `rx_bytes`, `tx_bytes`), `Probe` (TCP connect time through the tunnel to the first routed DNS server, else the
  peer's endpoint when routed), reconnect after
  `Spec.Reconnect`, `Down` after 180 s without a handshake.
- `internal/exits/exitstest/` (conformance `Run(t, factory)`: unknown exit, down exit, apply idempotence, hostile specs,
  same key twice, concurrent Dial/Apply) and `internal/exits/fake/` for tests of other streams.
- `internal/egress/` (new, added to the AGENTS.md SEC-2 list with it): the CONNECT listener bound only to the management
  address on `PortEgress`; request line and headers at most 8 KiB, 10 s read deadline, target must be an IP literal
  (else `400 bad-request`), `FuzzParseConnect`; `exits.Tokens` for the caller and `Allowed(device, exit)`; dials through
  `exits.Pool`, splices with idle timeout 5 min, at most 1024 connections overall and 256 per device; `exits.Meter` per
  device and exit; answers `403 token`, `403 exit-unknown`, `503 exit-down`, `502 dial-failed`, `503 busy`,
  `400 bad-request`; never logs `Proxy-Authorization`. `egress.AddrSource` (`EgressAddr(ctx) (netip.Addr, error)`).
- `internal/devices/docker/egress.go`, `internal/devices/fake/egress.go` (new files, no change to `Provider`): implement
  `egress.AddrSource` (docker: the server's endpoint on the management network; fake: a loopback, which the wiring binds
  while it advertises `192.0.2.1` in the plan, because `netplan` accepts only a global unicast egress address).
- `internal/blocklist/` (new, added to the AGENTS.md SEC-2 list with it): parses hosts and domain-list formats with caps
  (500000 domains, 32 MiB) and `FuzzParse` into a normalized sorted list with its SHA-256; `Fetcher` for the daily
  fetch of the lists the owner turned on (an `http.Client` injected; sources in DECISIONS 57).
- `internal/app/egress.go`: wiring of egress, the pool and the block list fetch (called from `app.go` by C's one line).

### Stream C: control plane and API

Files:

- `internal/store/migrations/00090_netplan.sql` (`device_net`: device, egress token in plain text (re-pushed after a
  sidecar restart), generation, applied generation, error, warnings, applied_at; `app_exits`: device, package, exit),
  `00091_dns_stats.sql` (`dns_daily`: day, device, domain, queries, blocked; `dns_hourly`: day, hour, device, queries,
  blocked, total_ms; seven days kept, at most 20000 domains per device and day, the rest counted as `(other)`),
  `00092_net_traffic.sql` (`net_daily`: day, device, exit, bytes, connections; `rule_daily`: day, rule, hits),
  `00093_blocklists.sql` (`blocklists`: id, sha256, domains, updated_at, error), and their sqlc queries.
- `internal/network/netplan.go`, `netplan_test.go` (new files in the package): `AppExit`, `SetAppExit`, egress tokens
  (implements `exits.Tokens` by SHA-256 digest), DNS statistics ingest and paging, the DNS query ring (last 2000 per
  device, memory only), traffic and rule-hit ingest (implements `exits.Meter`), `SetRules` with `version` (409 on a
  stale version), `UpdateExit` with a replacement config (refusing a private key another exit uses), `routing.Check`
  problems with field paths. Stream C also owns `internal/network/network.go` and `routing.go` (`changed`, `SetRules`,
  `UpdateExit`, `ImportWireGuard`), which no other stream changes.
- `internal/netapply/` (new): builds `netplan.Input`, compiles, pushes and calls the device as in "Control plane" over a
  `netplan.Client`; reads events and feeds `network` and the flow ring; serialized per device; polls `NetState`;
  `Applier.Apply(ctx, device)`, `Applier.Test(ctx, device, netplan.Conn)` for the route test, and `Watch` hooks.
- `internal/deviceapi/netuids.go`, `netuids_test.go` (new files): `NetDefaultSet`, `NetUIDs` and the `net.uids` event,
  `NetAvailable` (`NetState.available` decoded on its own type); `internal/deviceapi/deviceapitest/net.go` serves them.
- `internal/api/netapi/apply.go`, `dnsstats.go`, `appexit.go`, `traffic.go` (new files) and the changed operations in
  `netapi.go`; `internal/api/trafficapi` only for flows gaining `exit` and `rule`.
- `internal/app/netapply.go` (new): wiring, plus one line each in `internal/app/app.go` and `internal/api/api.go`.
- `internal/network/README.md`, `internal/netapply/README.md`, `internal/api/netapi/README.md`.

### Stream D: the panel

Starts after C's operations are on `main`. Files:

- `web/src/pages/network.tsx` (today a `Planned` placeholder that `routes.tsx` already imports for `/internet`, so
  `routes.tsx` does not change): the three views.
- `web/src/pages/internet/*.tsx` and `web/src/pages/internet/*-model.ts` with `*-model.test.ts` (bun tests).
- `web/src/pages/internet/app-traffic-row.tsx`: `AppTrafficRow({device, package, appName})`, the whole "Traffic goes"
  `SettingsRow` with the `ExitPicker`, the Routing button and the UDP note; `apps.tsx` imports it with one line and
  renders it with one more.
- `web/src/i18n/pending/internetp.json` (namespace `internetp`, since translations already has `internet`) and its
  line in `web/src/i18n/index.ts`.
- `docs/COVERAGE.md`: the "Pages/Internet" rows and the Apps `ExitPicker.onValueChange` and `Button.onClick: Routing`
  rows.

### Order

1. The contract (this change).
2. A, B and C in parallel against it (three agents). Each tests against the contract's types and its own fakes: A
   against `netplan.Decode` and `traffic.DecodeEvent`, B against `exits.Pool`, `exits.Tokens`, `exits.Meter`, C against
   a fake `netplan.Client`, `exits/fake` (or its own fake until B lands) and `deviceapitest`.
3. D when C's operations are on `main` and one of A, B or C has finished, so at most three agents run.

## Interfaces

| From → to  | Interface                                                                                                                                            | Where                                                                    |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| C → A      | `netplan.Client`: `PutNet(ctx, Sidecar) (Applied, error)` (`ErrStale`), `PutBlocklist(ctx, BlocklistRef, io.Reader)`, `NetState(ctx) (State, error)` | `internal/netplan/client.go`; implemented in `internal/sidecar` (A)      |
| A → C      | `NetEvents(ctx, func(traffic.Event))`: `flow` (with `exit`, `rule`), `alert`, `dns` (uid -1 when unknown), `miss`, `health` (incl. `dns-route`)      | `internal/netplan/client.go`, `internal/traffic/events.go`               |
| shared     | `netplan.Sidecar` JSON, `netplan.Index.Decide(Conn)` (sidecar and route test), `Index.AfterRefusal`, `Sidecar.Guarded`                               | `internal/netplan/netplan.go`, `decide.go`                               |
| A → B      | CONNECT `ip:port` with `Proxy-Authorization: Bearer`, `Popcan-Exit`; replies with `Popcan-Reason`                                                    | `internal/netplan` constants                                             |
| B → C      | `exits.Pool` (`Apply`, `Dial`, `Health`, `Probe`, `Close`)                                                                                           | `internal/exits/exits.go`; implemented in `internal/exits/wireguard` (B) |
| C → B      | `exits.Tokens` (`Device(token)`, `Allowed(device, exit)`), `exits.Meter` (`Add(device, exit, n)`)                                                    | `internal/exits/exits.go`; implemented in `internal/network` (C)         |
| B → C      | `egress.AddrSource` (`EgressAddr(ctx)`), `blocklist.Parse`, `blocklist.Fetcher`                                                                      | `internal/egress`, `internal/blocklist` (B)                              |
| C → device | `plan.Routes`, `Mitm`, `Default`, `Apps`, `DNS` (nil: skip), `Isolation`, `CAPEM`, `MitmWindows`                                                     | `internal/netplan/compile.go`, `internal/deviceapi`                      |
| C → D      | the operations below, through `web/src/api/api.gen.ts`                                                                                               | `internal/api/netapi`                                                    |
| D → apps   | `AppTrafficRow({device, package, appName})`                                                                                                          | `web/src/pages/internet/app-traffic-row.tsx`                             |

## Operations

New or changed operations, all in `internal/api/netapi` under `/api/v1/network` (scopes `network.read` and
`network.write`):

| Operation                                  | Method and path                                   | Body / answer                                                                                                                                                                                                      |
| ------------------------------------------ | ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `net-dns-get`, `net-dns-put` (changed)     | `GET`/`PUT /dns`                                  | adds `all` (filter system lookups too); `GET` adds `lists[{id, enabled, domains, updatedAt, error}]` from the daily fetch                                                                                          |
| `net-dns-stats`                            | `GET /dns/stats?device=&page=&pageSize=`          | `{total, blocked, averageMs, trend[24], resolverName, resolverAddress, domains[{domain, queries, blocked}], page, pageSize, domainsTotal}` for today in the server's zone                                          |
| `net-dns-log`                              | `GET /dns/log?device=&blocked=&after=&limit=`     | recent queries `{id, device, package, name, exit, blocked, time}` newest first, at most 200                                                                                                                        |
| `net-dns-allow`                            | `POST /dns/allow` `{domain}`                      | adds to `allow` (idempotent), answers the DNS settings                                                                                                                                                             |
| `net-safety-put` (changed)                 | `PUT /safety`                                     | `reconnect` takes 0 (never), 5, 10, 30                                                                                                                                                                             |
| `net-rules-get`, `net-rules-put` (changed) | `GET`/`PUT /rules`                                | `{default, rules, version, problems{ruleId: code}, hits{ruleId: n}}` (`hits` today); `PUT` takes `version`, 409 `stale` when it moved; 422 with `errors[{location: "body.rules[i].conditions[j].value", message}]` |
| `net-rules-test` (changed)                 | `POST /rules/test` `{device, app, host, time?}`   | `{exit, wanted, rule, index, source, reason}` from `netplan.Index.Decide` with `Conn.Packages = [app]` on the device's config compiled now (works before the device ever connected)                                |
| `net-exits` (changed)                      | `GET /exits`                                      | each exit adds `state`, `handshakeAt`, `rx`, `tx`, `latencyMs`, `error` from `exits.Pool.Health` and `routes` (apps and devices whose rules or choices use it)                                                     |
| `net-exit-update` (changed)                | `PATCH /exits/{id}`                               | adds `config` (a replacement WireGuard text)                                                                                                                                                                       |
| `net-exit-import` (changed)                | `POST /exits`                                     | refuses a private key another exit already uses (409 `duplicate-key`)                                                                                                                                              |
| `net-exit-probe`                           | `POST /exits/{id}/probe`                          | `{latencyMs}`                                                                                                                                                                                                      |
| `net-traffic-today`                        | `GET /traffic/today?device=`                      | `{items[{exit, bytes, connections}], total, measuredDirectOnlyForRouted: true}`; exits from egress, `direct` from routed apps' flows, `block` as connections; `device` optional (all devices)                      |
| `net-app-exit-get`, `net-app-exit-put`     | `GET`/`PUT /devices/{device}/apps/{package}/exit` | `{exit, effective, steered}`; `exit` is `default`, `direct`, `block` or an exit id, `default` clears the choice; `steered` says the app is routed (and so has no UDP)                                              |
| `net-apply-status`                         | `GET /devices/{device}/status`                    | `{generation, applied, error, features, warnings[]}`; warnings `no-dns-steering`, `routed-lookups-direct` (no `available.dns`), `udp-blocked-for-routed` (some app is routed)                                      |

Panel shapes: `DnsDomainCount.count = queries`, `blocked = blocked > 0`; `VpnConnectionCard.kind` from `Kind`
("WireGuard"), `statusText` from `state`, `handshakeAt`, `latencyMs` and `error`, `badge` omitted (no country source).

## Page notes

Pending strings D adds in `internetp.json`:

- `route.udpNote`: "Calls and other features that need UDP don't work for apps whose traffic can go through a VPN, until
  Popcan can carry UDP over a VPN." Shown in the VPN view, the Routing view and in `AppTrafficRow` when `steered`.
- `warn.noDnsSteering`, `warn.routedLookupsDirect`, `warn.udpBlockedForRouted`: one per `net-apply-status` warning.
- `traffic.directNote`: "Direct traffic counts only apps that can use a VPN." under "Where traffic went today".
- `route.noSni`: "Domain rules can't see connections that hide their name (an app's own encrypted DNS, ECH)." in the
  rule dialog's domain help.

## Coverage

Every row of `docs/COVERAGE.md` "Pages/Internet" (34) and the two Apps rows. Routes are panel routes; `view` is
`dns`, `vpn` or `route`.

| Row                                                          | Route                               | API                                                                                                                                                                                                       |
| ------------------------------------------------------------ | ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| story: Default                                               | `/internet`                         | net-dns-get (`lists`), net-resolvers, net-dns-stats, net-dns-log (`blocked=true`, 5)                                                                                                                      |
| story: CustomResolver                                        | `/internet`                         | net-dns-get (`resolver: custom`, `custom`)                                                                                                                                                                |
| story: Vpn                                                   | `/internet?view=vpn`                | net-exits, net-safety-get, net-rules-get, net-apply-status                                                                                                                                                |
| story: Routing                                               | `/internet?view=route`              | net-rules-get (`hits`), net-exits, net-traffic-today, net-rules-test                                                                                                                                      |
| story: RoutingInvalid                                        | `/internet?view=route`              | net-rules-get (`problems`: `exit` → "This VPN was removed. Pick another exit.")                                                                                                                           |
| control: Button.onClick (Add a server)                       | `/internet`                         | adds a custom server row, saved with net-dns-put                                                                                                                                                          |
| control: Button.onClick: Allow                               | `/internet`                         | net-dns-allow                                                                                                                                                                                             |
| control: Button.onClick: Edit (Always allow)                 | `/internet`                         | dialog over net-dns-get, saved with net-dns-put `allow`                                                                                                                                                   |
| control: Button.onClick: Full log                            | `/internet`                         | sheet over net-dns-log                                                                                                                                                                                    |
| control: DnsStats.onPageChange: DNS today                    | `/internet`                         | net-dns-stats `page`                                                                                                                                                                                      |
| control: DnsView.onResolver                                  | `/internet`                         | net-dns-put `resolver`                                                                                                                                                                                    |
| control: DropdownMenuItem.onSelect (Speed test, Show config) | `/internet?view=vpn`                | net-exit-probe, net-exit-config                                                                                                                                                                           |
| control: RadioGroup.onValueChange: DNS resolver              | `/internet`                         | net-dns-put `resolver`                                                                                                                                                                                    |
| control: RouteTestForm.onTest                                | `/internet?view=route`              | net-rules-test                                                                                                                                                                                            |
| control: RouteView.onRules                                   | `/internet?view=route`              | net-rules-put with `version`                                                                                                                                                                              |
| control: RoutingRuleEditor.onAdd                             | `/internet?view=route`              | rule dialog (app, device, domain, net, time; no `geo` yet), then net-rules-put                                                                                                                            |
| control: RoutingRuleEditor.onDefaultExitChange               | `/internet?view=route`              | net-rules-put `default`                                                                                                                                                                                   |
| control: RoutingRuleEditor.onEdit                            | `/internet?view=route`              | rule dialog, then net-rules-put                                                                                                                                                                           |
| control: RoutingRuleEditor.onRulesChange                     | `/internet?view=route`              | net-rules-put (order, enabled)                                                                                                                                                                            |
| control: SegmentedControl.onValueChange: DNS protocol        | `/internet`                         | net-dns-put `protocol`                                                                                                                                                                                    |
| control: SegmentedControl.onValueChange: Internet view       | `/internet?view=`                   | none (panel route)                                                                                                                                                                                        |
| control: SettingsSelect.onValueChange (per-device DNS)       | `/internet`                         | net-dns-put `devices`                                                                                                                                                                                     |
| control: SettingsSelect.onValueChange: Reconnect after       | `/internet?view=vpn`                | net-safety-put `reconnect`                                                                                                                                                                                |
| control: Switch.onCheckedChange: Ads and trackers            | `/internet`                         | net-dns-put `blocks.ads`                                                                                                                                                                                  |
| control: Switch.onCheckedChange: Adult content               | `/internet`                         | net-dns-put `blocks.adult`                                                                                                                                                                                |
| control: Switch.onCheckedChange: Fall back to plain DNS      | `/internet`                         | net-dns-put `fallback`                                                                                                                                                                                    |
| control: Switch.onCheckedChange: Kill switch                 | `/internet?view=vpn`                | net-safety-put `killSwitch`                                                                                                                                                                               |
| control: Switch.onCheckedChange: Malware and phishing        | `/internet`                         | net-dns-put `blocks.malware`                                                                                                                                                                              |
| control: Switch.onCheckedChange: Use the VPN's DNS           | `/internet?view=vpn`                | net-safety-put `vpnDns`                                                                                                                                                                                   |
| control: VpnConnectionCard.onConnect                         | `/internet?view=vpn`                | net-exit-update `enabled: true`                                                                                                                                                                           |
| control: VpnConnectionCard.onDisconnect                      | `/internet?view=vpn`                | net-exit-update `enabled: false`                                                                                                                                                                          |
| control: VpnConnectionCard.onEdit                            | `/internet?view=vpn`                | dialog, then net-exit-update `name`, `config`                                                                                                                                                             |
| control: VpnConnectionCard.onRemove                          | `/internet?view=vpn`                | net-exit-remove (rules keep pointing at it and show the problem)                                                                                                                                          |
| control: VpnImportOptions.onImport: Add a connection         | `/internet?view=vpn`                | `conf`: net-exit-import (`routing.ParseWireGuard`); `qr`: decoded in the browser with `BarcodeDetector` where available, then net-exit-import; `ovpn`, `service`, `tailscale`: shown as not available yet |
| Apps: control: ExitPicker.onValueChange                      | `/apps/:package`                    | `AppTrafficRow`: net-app-exit-get/put (exits from net-exits plus `default`)                                                                                                                               |
| Apps: control: Button.onClick: Routing                       | `/internet?view=route&device=&app=` | none; the route test is prefilled with the app and device                                                                                                                                                 |

## Limits and caps

Rules 200, conditions per rule 8, exits 32, uids 4096, app exits 1024, guard prefixes 64, DNS upstreams 8, allow list
500, block lists 3 (500000 domains each), config 1 MiB, block list 32 MiB, event line 1 MiB, event queue 4096, DNS cache
65536 (per uid and address), owner cache 4096, egress connections 1024 (256 per device), egress request head 8 KiB,
windows 30 minutes (device cap, clamped in `Compile`), DNS statistics 20000 domains per device and day for seven days,
DNS log 2000 per device in memory.

## Open items

- UDP other than DNS is rejected for routed apps by design (DECISIONS 53); UDP over an exit (WireGuard carries it) would
  need the route's `udp` port with TPROXY, so `NET_ADMIN` in the sidecar, and a UDP relay in egress.
- Without `available.dns` on the device routed apps' resolver lookups go direct and `net.dns.set` is not sent; the panel
  shows `routed-lookups-direct`.
- Android's DNS cache is per network: a name one app resolved through its route can answer another app from the cache
  (device DECISIONS 64). The sidecar's own cache is per uid.
- Domain rules miss connections with no SNI or Host and no lookup through the route listener (an app's own DoH, ECH).
- OpenVPN profiles, provider sign-ins and Tailscale exit nodes have no exit kind yet (`exits.Spec.Kind` is only
  `wireguard`); the rule dialog has no `geo` condition (the story's "Destination country") until a country source exists.
