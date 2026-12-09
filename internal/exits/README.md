# exits

Contract for the VPN exits the Popcan server runs for every device. A device's sidecar never holds a VPN key: it sends
a connection that should leave through an exit to the server's egress listener, which dials it through a `Pool`.

- `Apply` takes the full desired set of enabled exits and converges to it: exits not in the set stop, new ones start,
  changed ones restart. It is idempotent and returns once the set is accepted, not when tunnels are up. `Check` refuses
  more than `MaxExits` exits, duplicate or reserved ids (`direct`, `block`), unknown kinds (`wireguard` and `openvpn`
  exist), a reconnect delay above
  five minutes and two exits with the same WireGuard private key (one key is live in one place only, or the handshakes
  flap; the import refuses it too).
- `Dial` returns `ErrUnknown` for an exit not in the last applied set and `ErrDown` while the exit has no recent
  handshake. It never falls back to the host's own network: the kill switch is the sidecar's decision, and a refusal
  here is what it acts on.
- `Health` lists every applied exit in id order: state (`off`, `connecting`, `up`, `down`), last handshake, bytes
  received and sent since start, the last measured latency and an error code without content.
- `Probe` measures latency through the exit and stores it in `Health`; `ErrNoProbe` when there is nothing to connect to.
- `Reconnect` is the owner's "Reconnect after" setting: how long a down exit waits before it is brought up again; zero
  means never on its own.

- `Tokens` is how the egress listener knows the caller: `Device(token)` maps a per-device egress token to its device
  (implementations key by SHA-256 of the token and compare digests in constant time), `Allowed(device, exit)` says
  whether that device's rules or app choices may use the exit. `Meter.Add(device, exit, n)` counts bytes spliced through
  an exit for "Where traffic went today".
- `Spec` carries the kind's configuration (`WireGuard`, or `OpenVPN` with `Login`, the username and password from
  Stash) and prints and logs only its id and kind, never keys or the login.
- Only the main server runs exits; servers that joined it never receive exit specs or keys.

The implementations are `exits/wireguard` (userspace WireGuard on a netstack tun) and `exits/openvpn` (the OpenVPN
binary as a process feeding a netstack over a unix socket); `exits/mux` runs one pool per kind behind the contract.
`exits/exitstest` is the conformance suite and `exits/fake` the fake for other packages' tests.

Tailscale exit nodes are not a kind (docs/DECISIONS.md 77): the client library would roughly double the dependency
tree, and its dialer falls back to the host's network for addresses it does not route, which this contract forbids.

`ReasonDenied` (`exit-denied`) is the egress refusal for an exit the device may not use. Unlike `exit-unknown` and
`exit-down` it never allows a direct fallback.
