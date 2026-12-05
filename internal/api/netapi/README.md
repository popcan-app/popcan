# netapi

HTTP operations behind the Internet page's DNS, VPN and Routing views and the Apps page's "Traffic goes", all under
`/api/v1/network` with scopes `network.read` and `network.write` ([docs/INTERNET-PLAN.md](../../docs/INTERNET-PLAN.md),
Operations).

- `Register(s, network)`: resolver presets, DNS settings with `all` and the block lists' state, DNS statistics for
  today (paged), the DNS log (at most 200), always-allow, safety, versioned rules (`409 stale` when the version moved,
  `422` with `errors[{location, message}]` for invalid fields), WireGuard import (`409 duplicate-key`), update with a
  replacement config, removal, the config without keys, and where traffic went today.
- `RegisterApply(s, network, applier)`: the route test on the device's plan compiled now (`netplan.Index.Decide`), the
  exits with the pool's health and the rules and apps that use them, latency probes (`503` without a pool), the apply
  status with its warnings, and the per-app exit with `effective` and `steered` (routed apps have no UDP but DNS).

Private keys never appear in an answer.
