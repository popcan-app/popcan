# netapi

HTTP operations behind the Internet page's DNS, VPN and Routing views and the Apps page's "Traffic goes", all under
`/api/v1/network` with scopes `network.read` and `network.write` (Operations below).

- `Register(s, network)`: resolver presets, DNS settings with `all` and the block lists' state, DNS statistics for
  today (paged), the DNS log (at most 200), always-allow, safety, versioned rules (`409 stale` when the version moved,
  `422` with `errors[{location, message}]` for invalid fields), WireGuard import (`409 duplicate-key`), update with a
  replacement config, removal, the config without keys, and where traffic went today.
- `RegisterApply(s, network, applier)`: the route test on the device's plan compiled now (`netplan.Index.Decide`), the
  exits with the pool's health and the rules and apps that use them, latency probes (`503 exit-unavailable` without a pool or while the exit is down,
  `409 no-probe-target` when nothing inside the tunnel can be probed), the apply
  status with its warnings, and the per-app exit with `effective` and `steered` (routed apps have no UDP but DNS).

Private keys never appear in an answer.

## Operations

| Operation                                    | Method and path                                   | Body / answer                                                                                                                                                                                                      |
| -------------------------------------------- | ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `net-dns-get`, `net-dns-put` (changed)       | `GET`/`PUT /dns`                                  | adds `all` (filter system lookups too); `GET` adds `lists[{id, enabled, domains, updatedAt, error}]` from the daily fetch; both answer `version`, `PUT` takes an optional `version`, 409 `stale` when it moved     |
| `net-dns-stats`                              | `GET /dns/stats?device=&page=&pageSize=`          | `{total, blocked, averageMs, trend[24], resolverName, resolverAddress, domains[{domain, queries, blocked}], page, pageSize, domainsTotal}` for today in the server's zone                                          |
| `net-dns-log`                                | `GET /dns/log?device=&blocked=&after=&limit=`     | recent queries `{id, device, package, name, exit, blocked, time}` newest first, at most 200                                                                                                                        |
| `net-dns-allow`                              | `POST /dns/allow` `{domain}`                      | adds to `allow` (idempotent), answers the DNS settings                                                                                                                                                             |
| `net-safety-get`, `net-safety-put` (changed) | `GET`/`PUT /safety`                               | `reconnect` takes 0 (never), 5, 10, 30; both answer `{killSwitch, vpnDns, reconnect, version}`, `PUT` takes an optional `version`, 409 `stale` when it moved                                                       |
| `net-rules-get`, `net-rules-put` (changed)   | `GET`/`PUT /rules`                                | `{default, rules, version, problems{ruleId: code}, hits{ruleId: n}}` (`hits` today); `PUT` takes `version`, 409 `stale` when it moved; 422 with `errors[{location: "body.rules[i].conditions[j].value", message}]` |
| `net-rules-test` (changed)                   | `POST /rules/test` `{device, app, host, time?}`   | `{exit, wanted, rule, index, source, reason}` from `netplan.Index.Decide` with `Conn.Packages = [app]` on the device's config compiled now (works before the device ever connected)                                |
| `net-exits` (changed)                        | `GET /exits`                                      | each exit adds `state`, `handshakeAt`, `rx`, `tx`, `latencyMs`, `error` from `exits.Pool.Health` and `routes` (apps and devices whose rules or choices use it)                                                     |
| `net-exit-update` (changed)                  | `PATCH /exits/{id}`                               | adds `config` (a replacement WireGuard text)                                                                                                                                                                       |
| `net-exit-import` (changed)                  | `POST /exits`                                     | refuses a private key another exit already uses (409 `duplicate-key`)                                                                                                                                              |
| `net-exit-probe`                             | `POST /exits/{id}/probe`                          | `{latencyMs}`; 409 `no-probe-target` when the config names nothing to connect to                                                                                                                                   |
| `net-traffic-today`                          | `GET /traffic/today?device=`                      | `{items[{exit, bytes, connections}], total, measuredDirectOnlyForRouted: true}`; exits from egress, `direct` from routed apps' flows, `block` as connections; `device` optional (all devices)                      |
| `net-app-exit-get`, `net-app-exit-put`       | `GET`/`PUT /devices/{device}/apps/{package}/exit` | `{exit, effective, steered}`; `exit` is `default`, `direct`, `block` or an exit id, `default` clears the choice; `steered` says the app is routed (and so has no UDP)                                              |
| `net-apply-status`                           | `GET /devices/{device}/status`                    | `{generation, applied, error, features, warnings[]}`; warnings `no-dns-steering`, `routed-lookups-direct` (no `available.dns`), `udp-blocked-for-routed` (some app is routed)                                      |

The panel (`web/src/pages/network.tsx` and `web/src/pages/internet`) maps them onto the kit: `DnsDomainCount.count = queries`, `blocked = blocked > 0`; `VpnConnectionCard.kind` from `kind`, `statusText` from `state`, `latencyMs` and `error`, no `badge` (no country source).
