# exits

Contract for the VPN exits the Popcan server runs for every device. A device's sidecar never holds a VPN key: it sends
a connection that should leave through an exit to the server's egress listener, which dials it through a `Pool`.

- `Apply` takes the full desired set of enabled exits and converges to it: exits not in the set stop, new ones start,
  changed ones restart. It is idempotent and returns once the set is accepted, not when tunnels are up. `Check` refuses
  more than `MaxExits` exits, duplicate or reserved ids (`direct`, `block`), unknown kinds and a reconnect delay above
  five minutes.
- `Dial` returns `ErrUnknown` for an exit not in the last applied set and `ErrDown` while the exit has no recent
  handshake. It never falls back to the host's own network: the kill switch is the sidecar's decision, and a refusal
  here is what it acts on.
- `Health` lists every applied exit in id order: state (`off`, `connecting`, `up`, `down`), last handshake, bytes
  received and sent since start, the last measured latency and an error code without content.
- `Probe` measures latency through the exit and stores it in `Health`.
- `Reconnect` is the owner's "Reconnect after" setting: how long a down exit waits before it is brought up again; zero
  means never on its own.

The implementation (`exits/wireguard`, userspace WireGuard on a netstack tun) is planned in
[docs/INTERNET-PLAN.md](../../docs/INTERNET-PLAN.md); a conformance suite (`exits/exitstest`) comes with it.
