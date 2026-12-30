# network

Keeps the traffic state of the phone: its CA (created on first use, stored in `device_ca`), the decrypt policies
(stored in `traffic_policies`), task windows, pinning evidence and the flow ring. A window opened with a lease opens only when `Holds` confirms that the lease, a work id
the server issued, holds that app (`ErrLease` otherwise); `LeaseEnded` closes the windows of a work. `Watch` tells the fleet and
`internal/netapply` when something the phone's network plan depends on changed.

Capture is on by default (DECISIONS 117): `Pol`'s default is `always` for every app without a row of its own, and
`SetDefault` (the owner's switch `network.mitm`, default on) turns it off or on again. A row is the
owner's choice and always wins: `never` is stored too, and `SetPolicy` with mode `default` (`traffic.Inherit`) deletes
the row. The default only reaches the phone once it trusts its CA as a system CA (`NoteSystemCA`, from `ca.list`
entries of source `boot`, i.e. `POPCAN_CA_CERTS`; `SystemCA` compares it with the current CA, so a rotated CA waits for
the next boot), because apps that ignore user CAs would fail every connection otherwise; `DefaultOn` combines both.
A device without feature `caCerts` is noted as unable to trust one, since a restart would not help there.
`Capture(package)` says what happens to one app now: its mode, whether it is the owner's own, the default, a
state (`on`, `window`, `owner-off`, `default-off`, `browser`, `no-consent`, `restart`, `unsupported`) and the hosts it pinned;
`DeviceCapture()` says the same for the default on the phone (`on`, `default-off`, `restart`,
`unsupported`). `OpenWindow` refuses an app without a row of its own with `ErrRestart` while the default is on but
not yet in effect on the phone, since such a window would decrypt nothing.

`AddFlow` stores a flow a sidecar reported (never marked replay) and gives `Replays` (`traffic.Replays`) what a replay
of it needs; `ClearFlows` forgets both. When an app becomes `never`, by its row or by the default, what was read of it is
forgotten at once: its flows keep only their outline (`traffic.Flow.Outline`: app, host, exit, sizes, times) and their
requests cannot be replayed. A flow that ends later, or a replay under way, is cut down the same way. `Replay(work, flow, change)` (DECISIONS 123) sends again a decrypted `GET` or
`HEAD` an app made in that work, with another path or query: the flow must be the work's own and not a replay, the
app's capture state `on` or `window` (an owner's Never refuses, `ErrReplayPrivate`), `Holds` must still say the work
holds the app (`ErrReplayLease`), then `Replays.Plan` and the sender set with `SetReplaySender` (the fleet's sidecar
client). The answer is stored in the ring as a flow of the work with `Replay` set, its credential headers redacted like
any other, and returned with its bodies.

## Internet page state

- DNS settings (`network_config` `dns`), the "filter system lookups too" switch (`dnsAll`), `AllowDomain` (idempotent,
  at most 500 entries), safety (`reconnect` only 0, 5, 10 or 30 seconds) and the block lists' state (`blocklists`:
  hash, domain count, last error; `RecordBlocklist` and `BlocklistFailed` are for the daily fetch).
- DNS and safety have a version (`dnsVersion`, `safetyVersion`) that every change, `AllowDomain` included, increments.
  `SetDNSSettings` and `SetSafety` take the version the change was made from and answer `ErrStale` when it moved; `nil`
  skips the check. `DNSView` and `SafetyView` read value and version together.
- `device` conditions of rules saved while a server ran several devices are dropped on read (`withoutDevices`, DECISIONS
  135), since one would make the whole plan invalid; a rule never gets looser by it, so one to `direct` is turned off.
- Rules with a version (`rulesVersion`): `SetRules(rules, version)` answers `ErrStale` unless `version` equals the
  stored one and then increments it; invalid rules are refused as `*InvalidRules` with field paths such as
  `body.rules[2].conditions[0].value` before anything is stored. `Rules` adds `problems` (rules or the default pointing
  at a removed exit) and today's `hits`.
- WireGuard exits: `ImportWireGuard` and `UpdateExit` (with an optional replacement config) refuse a private key
  another exit already uses (`ErrDuplicateKey`), with the check and the write serialized so two concurrent imports of
  one key cannot both pass; `ExitSpecs` gives the enabled exits as `exits.Spec` for the pool;
  `ExitRoutes` lists the rules and app choices that use each exit.
- Machines as exits (`machines.go`): `SetMachines` takes a `machines.Lines`. A machine that is an exit has the id `m-…`,
  in rules and choices like any other, but no row here: its name, and whether it is one, belong to its machine, so
  `ChangeExit` and `RemoveExit` do not know it. The machine the phone is on is listed with `here` and gets no spec. An
  exit that is gone is a problem of its rules, as a removed VPN is, and its apps are blocked.
- OpenVPN exits (`ov-…` ids): `ImportOpenVPN(name, profile, username, password)` parses the profile with
  `routing.ParseOpenVPN`; a profile with `auth-user-pass` needs a login (`ErrLogin`), taken from the arguments or the
  profile's inline `<auth-user-pass>`, and stores it in Stash through `SetSecrets` as a private password entry ("VPN:
  name"; `ErrSecrets` when Stash is unavailable). The row keeps the parsed profile (certificates and the client key
  in plain text, like WireGuard keys), the username and the Stash id; the password is only in Stash. `ChangeExit` takes
  a new name, state, profile, username or password (an empty password keeps the stored one; a profile that no longer
  needs a login drops the Stash entry after the row is written); `RemoveExit` drops it too. `ExitSpecs` reads the
  password from Stash on every call (reader "Internet: VPN"); when that fails the exit gets no login and its pool
  reports `login`. `ExitConfig` shows the profile without the key, the TLS keys and the password.
- `SetExitValidator` (the composition root passes the exit pool): `ImportOpenVPN` and a profile change refuse a profile
  the pool would refuse (`routing.ErrOpenVPN`, e.g. one that grows past the profile or block cap once certificates are
  re-wrapped), and `ExitSpecs` leaves out any enabled row the pool refuses on its own, so one bad row never keeps the
  other exits from being applied. Without a validator nothing extra is checked.
- Per-app exits (`app_exits`): `default` clears the choice; `direct`, `block` or an existing exit id; supports `pkg` or `pkg@<user>`, at most 1024 entries.
- Egress token (`device_net`, plain text so it can be pushed again after a sidecar restart): 32 random bytes,
  base64url. `Device(token)` implements `exits.Tokens` by comparing SHA-256 digests in constant time;
  `Allowed(device, exit)` is true only for exits the phone's enabled rules, the rules' default, its app choices or the approved declarations of apps (`AllowDeclared`, set by `internal/netapply` before each plan goes out) use; the answer is cached and a cache entry computed
  across a change is discarded, so a removed exit is never allowed from a stale cache. Tokens are never printed (`NetRecord.String`) or returned by
  `PeekRecord`.
- `NetRecord`, `SetGeneration` and `SetApplyResult` hold the apply state for the phone.

## Statistics

- `RecordDNS` (from sidecar events) keeps the last 2000 queries in memory (`DNSLog`
  answers at most 200, newest first) and counts per day and domain (`dns_daily`) and per hour (`dns_hourly`).
  At most 20000 domains per day, the rest counted as `(other)`, which is decided before the write begins, so a flood of
  new names does not hold up a change of settings; seven days are kept.
- `RecordFlow` counts connections per exit (`direct`, `block` or an exit id), bytes of direct flows, and rule hits
  (`rule_daily`); `Add` implements `exits.Meter` for bytes spliced through an exit (`net_daily`).
- Counters are buffered in memory (at most 50000 keys of each kind; new keys beyond that are dropped, new domains go to
  `(other)`) and written by `Flush` in one transaction, all or none, which every read runs first. Flushes are serialized (the domain cap holds under
  concurrent reads) and counts of a failed flush go back into the buffer for the next flush. Days are in the zone
  `SetZone` gives (the server's), looked up once and again after `ZoneChanged`.
- `SetRules` answers with today's hits; when reading them fails after the rules were saved it answers with empty hits
  rather than an error, so a client never retries a committed change with a stale version.

## Country and tags

An exit has a `country` (two capital letters) and up to 8 `tags` (lowercase words), both set by the owner in `net-exit-update` and kept with the exit. Skills ask for an exit by these and never by its name (DECISIONS 150).
