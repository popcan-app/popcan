# netplan

Pure compiler and evaluator of a device's network plan (DECISIONS 51, [docs/INTERNET-PLAN.md](../../docs/INTERNET-PLAN.md)).
No I/O, no clock: the caller passes `Input.Now` and the generation.

## Compile

`Compile(Input) (Plan, error)` turns the server's state for one device (DNS settings, safety, rules, exits, per-app exit
choices, decrypt policies with consent, open windows, pinned hosts, the device's uid map, its CA, its egress address and
token, block list hashes and the device's features) into:

- the device calls: one route `popcan` (`tcp` 7310, `dns` 7311, never `udp`, so the device rejects other UDP and QUIC
  falls back to TCP), the MITM listener (7312, ports 80 and 443), the default route, one `net.apps.set` choice per uid
  (route, `mitm`, `decrypt`; a shared uid carries `uid`), `net.dns.set` (port 7311 when the device has `dnsSteering`,
  `all` from the owner's switch), the isolation ports, the CA to add and the windows to open;
- the sidecar config `Sidecar`, which the server sends with `PUT /v1/net`.

Guarantees:

- Deterministic: equal input gives byte-equal `Encode(plan.Sidecar)` and equal device calls, whatever the order of
  slices or maps in `Input`.
- An app stays direct in the kernel only when its own exit (or the global default when it has none) is `direct` and no
  enabled rule with another exit could match it: a rule can match unless one of its `app` or `device` conditions excludes
  the app or the device. Every other app goes to `popcan` and the sidecar decides per connection. The default route is
  `popcan` when an app with no own choice could leave directly, so apps installed before the next compile are not leaked.
- Decryption is planned only for policies `always` or `task` with the owner's consent; without the device feature
  `mitmWindows` no `decrypt` is sent.
- The compiled config always passes `Validate`; an input that cannot (bad device id, location, egress address or token,
  invalid rules) is refused with `ErrConfig`.

## Sidecar config

`Decode` reads at most `MaxConfig` (1 MiB), refuses unknown fields, trailing data and any other `Version`, and runs
`Validate`: ports in range, an IP literal egress address, a 32 to 128 character token, at most 4096 uids in
10000-29999 with valid package names, rules that `routing.Check` accepts, exit ids that are not `direct` or `block`,
DNS upstreams (`system`, `plain` IP, `dot` IP with a server name, `doh` https URL without user info), at most the three
known block lists by SHA-256, CA PEMs up to 16 KiB, and caps on every list. `Encode` validates before it marshals.

## Decide

`NewIndex(&sidecar).Decide(Conn)` is the per-connection decision of the sidecar and of the panel's route test, so the
dry run and the data plane cannot disagree. The first enabled rule that matches any package of the connection's uid
wins (`Index`, `Rule`, source `rule`), then the app's own exit (source `app`), then the rules' default (source
`default`), then `direct`. An exit that is not enabled in the config (a removed VPN) gives `block` while the kill switch
is on and `direct` otherwise, with reason `exit-missing`; `Wanted` keeps what the rule asked for. A uid not in the map
matches no `app` condition.

## Egress

The sidecar reaches an exit with `CONNECT host:port HTTP/1.1` to `Egress.Addr`, `Proxy-Authorization: Bearer <token>`
and `Popcan-Exit: <id>`, one TCP connection per proxied connection. The server answers `200` and splices, or `403`,
`502` or `503` with `Popcan-Reason` (`token`, `exit-unknown`, `exit-down`, `dial-failed`, `busy`, `bad-request`).

`IsolationPorts(apiPort)` is the sorted list the server registers with `net.isolation.set`: the sidecar's API port and
the three listener ports.
