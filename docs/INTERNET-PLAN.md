# Internet page plan

How the Internet page (label `Pages/Internet`: views DNS, VPN and Routing) and the Apps page's "Traffic goes" become
real. Decisions are in [DECISIONS.md](DECISIONS.md) 51; the contract is in code: `internal/netplan` (config, compiler,
per-connection decision, egress protocol constants), `internal/exits` (the exit pool contract) and the event types in
`internal/traffic/events.go`.

## Data plane

```
app socket ─ kernel (popcan-net) ─┬ direct apps ──────────────────────────────────────────── internet
                                  ├ route "popcan" tcp → sidecar :7310 ─ Decide ─┬ direct ──── internet
                                  │                                              ├ block (RST)
                                  │                                              └ exit id ─ CONNECT ─ server :7320 ─ exits.Pool (WireGuard) ─ internet
                                  ├ mitm ports 80/443 → sidecar :7312 ─ decrypt? ─ same Decide for the upstream
                                  └ DNS (route "dns" and net.dns.set) → sidecar :7311 ─ block lists ─ Decide(name) ─ resolver or exit DNS
```

Ports are fixed defaults in `netplan`: 7310 tcp, 7311 dns, 7312 mitm on the device's loopback; 7320 egress on the
server's management-network address. All four plus the sidecar API port (7300) are in `net.isolation.set`.

## Control plane

Per device, on device connect and on every relevant change (DNS, safety, exits added/removed/enabled, rules, app exits,
decrypt policies and consent, windows, pins, `net.uids` events, exit health does not recompile), the server:

1. builds `netplan.Input` from the database and the device's `net.uids`, `hello` features and `net.state.available`;
2. runs `netplan.Compile` (pure);
3. pushes block lists the sidecar lacks, then `PUT /v1/net` with `plan.Sidecar`;
4. calls the device, in this order so no app is steered to a listener that is not configured yet:
   `net.isolation.set` (`plan.Isolation` + sidecar port), `ca.add` (`plan.CAPEM`, skipped when `ca.list` has its
   SHA-256), `net.routes.set` (`plan.Routes`, `plan.Mitm`), `net.default.set` (`plan.Default`), `net.apps.set`
   (`plan.Apps`, in chunks of 1024), `net.dns.set` (`plan.DNS`), `net.mitm.window` (`plan.MitmWindows`);
5. records the applied generation and any error per device (`device_net`), shown in the panel.

Every step is idempotent; a failed step leaves the generation unapplied and is retried with backoff (at most every
30 s) and on the next change. Applies for one device are serialized; different devices apply in parallel (at most 4).

## Stream split

Three streams, at most three agents at once (WORK-7). Each owns its files; shared files change only through the
interfaces below.

### Stream A: sidecar data plane

Files:

- `internal/sidecar/net.go`, `net_test.go`: `PUT /v1/net` (body ≤ `netplan.MaxConfig`, `netplan.Decode`, 409 `stale`
  for a generation lower than the current one, 200 `{generation}`), `PUT /v1/net/blocklists/{id}` (body ≤
  `netplan.MaxBlocklist`, `Popcan-SHA256` must match), `GET /v1/net/events` (newline `traffic.EncodeEvent`, one reader at
  a time, bounded queue of 4096 events, drops counted in a `miss` event), `GET /v1/net/state` (`{generation, listeners,
  blocklists}`); `Client.PutNet`, `Client.PutBlocklist`, `Client.NetEvents`, `Client.NetState` in `client.go`.
- `internal/sidecar/netdata/` (new package, one job: run the listeners): `tcp.go` (accept on 7310, owner uid,
  `SO_ORIGINAL_DST`, optional sniff of SNI or Host with 256 ms and 16 KiB caps through `traffic.ParseClientHello`,
  `Index.Decide`, then direct dial, RST, or `egress.go`), `owner_linux.go` (sock_diag `NETLINK_INET_DIAG` through
  `golang.org/x/sys/unix`, `/proc/net/tcp` and `tcp6` fallback; bounded LRU of 4096), `egress.go` (CONNECT client),
  `dns.go` (UDP and TCP on 7311, upstreams plain/DoT/DoH, fallback, block lists, allow list, VPN DNS through egress,
  IP-to-name cache of 65536 entries with TTL, a `DNSQuery` event per query), `blocklist.go` (sorted suffix set built
  from the pushed list, linear-time lookup), `mitm.go` (starts `internal/mitm.Proxy` on 7312 with the pushed CA,
  `Decide` and `Dial` hooks bound to the same index; decrypts only `always` apps and `task` apps with a window until
  `Until`; pins seeded from the config), `health.go`.
- `internal/sidecar/run.go`: start `netdata` after the first config; `cmd/popcan`: `import _ "time/tzdata"` for the
  sidecar's time rules.
- `internal/traffic`: nothing new; it only uses `EncodeEvent`.

Message bodies are never parsed here beyond the SNI/Host sniff, which stays inside `internal/traffic`. The DNS wire
parser is `golang.org/x/net/dns/dnsmessage` (standard-library family; run `evaluate_dependency` first); DNS messages from
upstreams are untrusted, so the parsing helpers live in a new `internal/traffic/dnswire.go` with caps and a fuzz target.

### Stream B: server exits and egress

Files:

- `internal/exits/wireguard/` (new implementation): one userspace WireGuard device per spec on
  `golang.zx2c4.com/wireguard/tun/netstack`, `Apply`, `Dial`, `Health` from the device's IPC (`last_handshake_time`,
  `rx_bytes`, `tx_bytes`), `Probe` (TCP connect time to the peer's endpoint through the tunnel, or a configurable probe
  host), reconnect after `Spec.Reconnect`, `Down` after 180 s without a handshake.
- `internal/exits/exitstest/` (conformance `Run(t, factory)`: unknown exit, down exit, apply idempotence, hostile specs,
  concurrent Dial/Apply) and `internal/exits/fake/` for tests of other streams.
- `internal/egress/` (new): the CONNECT listener on `PortEgress` of the management address; `Tokens` interface
  (`Device(token) (string, bool)`, constant-time), checks `Popcan-Exit` against the device's allowed exits, dials through
  `exits.Pool`, splices with idle timeout 5 min, at most 1024 connections overall and 256 per device, bytes per device and
  exit counted for the "Where traffic went today" share; answers `403 token`, `403 exit-unknown`, `503 exit-down`,
  `502 dial-failed`, `503 busy`, `400 bad-request`.
- `internal/devices`: `Provider.EgressAddr(ctx) (netip.Addr, error)`, the server's address on the management network
  (`devices/docker` from `Self`'s endpoint on `popcan-devices`, `devices/fake` a loopback); `devicestest` covers it.
- `internal/app/egress.go`: wiring.

### Stream C: control plane, API and panel

Files:

- `internal/store/migrations/00090_netplan.sql` (`device_net`: device, egress token, generation, applied generation,
  error, applied_at; `app_exits`: device, package, exit), `00091_dns_stats.sql` (`dns_daily`: day, device, domain,
  queries, blocked; `dns_hourly`: day, hour, device, queries, blocked, total_ms; seven days kept, at most 20000 domains per
  device and day, the rest counted as `(other)`), `00092_exit_traffic.sql` (`exit_daily`: day, device, exit, bytes), and
  their sqlc queries.
- `internal/network/`: `AppExit`, `SetAppExit`, egress tokens, DNS statistics ingest and paging, the DNS query ring
  (last 2000 per device, memory only, like flows), exit traffic ingest, `SetRules` with `version` (409 on a stale version),
  `UpdateExit` with a replacement config, `routing.Check` problems with field paths.
- `internal/netapply/` (new): builds `netplan.Input`, compiles, pushes and calls the device as in "Control plane"; reads
  events and feeds `network` and the flow ring; serialized per device; `Applier.Apply(ctx, device)` and `Watch` hooks.
- `internal/deviceapi`: `NetDefaultSet`, `NetUIDs` and the `net.uids` event, `NetState.Available`; `deviceapitest` serves
  them.
- `internal/blocklist/` (new SEC-2 package, added to AGENTS.md with it): parses hosts and domain-list formats with caps
  (500000 domains, 32 MiB) and a fuzz target; the daily fetch runs in `netapply`.
- `internal/api/netapi`, `internal/api/trafficapi`: the operations below.
- `web/src/pages/internet/*` and the Apps page's "Traffic goes" row; strings in `web/src/i18n/pending/internet.json`.
- `docs/COVERAGE.md`, `docs/PLAN.md`, `README.md`s.

### Interfaces between streams

| From → to  | Interface                                                                                                                  | Where                                                            |
| ---------- | -------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| C → A      | `netplan.Sidecar` JSON over `PUT /v1/net`; block lists over `PUT /v1/net/blocklists/{id}`                                  | `internal/netplan/netplan.go`, `internal/sidecar`                |
| A → C      | `traffic.Event` lines (`flow` with `exit`, `alert`, `dns`, `miss`, `health`) over `GET /v1/net/events`                     | `internal/traffic/events.go`                                     |
| A → B      | CONNECT with `Proxy-Authorization`, `Popcan-Exit`; replies with `Popcan-Reason`                                            | `internal/netplan` constants                                     |
| B → C      | `exits.Pool` (`Apply`, `Dial`, `Health`, `Probe`, `Close`), `egress.Tokens`, `egress` byte counters, `Provider.EgressAddr` | `internal/exits/exits.go`, `internal/egress`, `internal/devices` |
| C → device | `plan.Routes`, `Mitm`, `Default`, `Apps`, `DNS`, `Isolation`, `CAPEM`, `MitmWindows`                                       | `internal/netplan/compile.go`, `internal/deviceapi`              |
| shared     | `netplan.Index.Decide` for the sidecar and the route test                                                                  | `internal/netplan/decide.go`                                     |

Order: the contract (this change) first; A, B and C start together against it, B's `exits/fake` and A's `sidecar.Client`
methods land first so C can test against them; the panel lands last in C.

## Operations

New or changed operations (`/api/v1/network` unless a path is given; scopes `network.read` and `network.write`,
`traffic.*` for the device paths that exist):

| Operation                                  | Method and path                                      | Body / answer                                                                                                                                                                                          |
| ------------------------------------------ | ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `net-dns-get`, `net-dns-put` (changed)     | `GET`/`PUT /dns`                                     | adds `all` (filter system lookups too)                                                                                                                                                                 |
| `net-dns-stats`                            | `GET /dns/stats?device=&page=&pageSize=`             | `{total, blocked, averageMs, trend[24], resolverName, resolverAddress, domains[{domain, queries, blocked}], page, pageSize, domainsTotal}` for today in the server's zone                              |
| `net-dns-log`                              | `GET /dns/log?device=&blocked=&after=&limit=`        | recent queries `{id, device, package, name, exit, blocked, time}` newest first, at most 200                                                                                                            |
| `net-dns-allow`                            | `POST /dns/allow` `{domain}`                         | adds to `allow` (idempotent), answers the DNS settings                                                                                                                                                 |
| `net-safety-put` (changed)                 | `PUT /safety`                                        | `reconnect` takes 0 (never), 5, 10, 30                                                                                                                                                                 |
| `net-rules-get`, `net-rules-put` (changed) | `GET`/`PUT /rules`                                   | `{default, rules, version, problems{ruleId: code}}`; `PUT` takes `version`, 409 `stale` when it moved; 422 with `errors[{location: "body.rules[i].conditions[j].value", message}]` for invalid content |
| `net-rules-test` (changed)                 | `POST /rules/test` `{device, app, host, time?}`      | `{exit, wanted, rule, index, source, reason}` from `netplan.Index.Decide` on the device's compiled config                                                                                              |
| `net-exits` (changed)                      | `GET /exits`                                         | each exit adds `state`, `handshakeAt`, `rx`, `tx`, `latencyMs`, `error` from `exits.Pool.Health` and `routes` (apps and devices whose rules or choices use it)                                         |
| `net-exit-update` (changed)                | `PATCH /exits/{id}`                                  | adds `config` (a replacement WireGuard text)                                                                                                                                                           |
| `net-exit-probe`                           | `POST /exits/{id}/probe`                             | `{latencyMs}`                                                                                                                                                                                          |
| `net-traffic-today`                        | `GET /traffic/today?device=`                         | `[{exit, bytes}]` for today                                                                                                                                                                            |
| `net-app-exit-get`, `net-app-exit-put`     | `GET`/`PUT /api/v1/devices/{id}/apps/{package}/exit` | `{exit: "default"                                                                                                                                                                                      | "direct" | "block" | <exit id>, effective}`; `default` clears the choice |
| `net-apply-status`                         | `GET /api/v1/devices/{id}/network`                   | `{generation, applied, error, features}`                                                                                                                                                               |

## Coverage

Every row of `docs/COVERAGE.md` "Pages/Internet" (34) and the two Apps rows. Routes are panel routes; `view` is
`dns`, `vpn` or `route`.

| Row                                                          | Route                               | API                                                                                                                                                                                                       |
| ------------------------------------------------------------ | ----------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| story: Default                                               | `/internet`                         | net-dns-get, net-resolvers, net-dns-stats, net-dns-log (`blocked=true`, 5)                                                                                                                                |
| story: CustomResolver                                        | `/internet`                         | net-dns-get (`resolver: custom`, `custom`)                                                                                                                                                                |
| story: Vpn                                                   | `/internet?view=vpn`                | net-exits, net-safety-get, net-rules-get                                                                                                                                                                  |
| story: Routing                                               | `/internet?view=route`              | net-rules-get, net-exits, net-traffic-today, net-rules-test                                                                                                                                               |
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
| control: RoutingRuleEditor.onAdd                             | `/internet?view=route`              | rule dialog, then net-rules-put                                                                                                                                                                           |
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
| Apps: control: ExitPicker.onValueChange                      | `/apps/:package`                    | net-app-exit-put (exits from net-exits plus `default`)                                                                                                                                                    |
| Apps: control: Button.onClick: Routing                       | `/internet?view=route&device=&app=` | none; the route test is prefilled with the app and device                                                                                                                                                 |

## Limits and caps

Rules 200, conditions per rule 8, exits 32, uids 4096, app exits 1024, DNS upstreams 8, allow list 500, block lists 3
(500000 domains each), config 1 MiB, block list 32 MiB, event line 1 MiB, event queue 4096, DNS cache 65536, owner
cache 4096, egress connections 1024 (256 per device), windows 30 minutes (device cap), DNS statistics 20000 domains per
device and day for seven days, DNS log 2000 per device in memory.

## Open items

- Routed apps' resolver lookups follow the route only with `available.dns` on the device; without it the panel says
  their lookups leave directly (`netplan.Features.RoutedLookups`, filled from `NetState.available.dns` by Stream C, is the hook; `Compile` does not depend on it yet).
- OpenVPN profiles, provider sign-ins and Tailscale exit nodes have no exit kind yet (`exits.Spec.Kind` is only
  `wireguard`).
- UDP other than DNS is rejected for routed apps by design; apps that need it stay direct.
