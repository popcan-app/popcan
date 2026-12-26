# exits/wireguard

The `exits.Pool` implementation: one userspace WireGuard device per exit on `golang.zx2c4.com/wireguard` and
gVisor's netstack. No root, no kernel interface, no capabilities; the only host resource an exit uses is one UDP
socket (`conn.NewDefaultBind`) towards its peer. Connections through an exit live entirely in the netstack, so a
refused or failed exit can never fall back to the host's network.

## Configuration

`New(Options)`: `Log`, `Now` (clock for health and reconnect decisions), `Resolve` (endpoint host names; default the
system resolver, used only for the peer's endpoint, never for an app's target), `DownAfter` (default 180 s), `Tick`
(how often down exits are checked for a reconnect, default 5 s).

## Behaviour

- `Apply` runs `exits.Check`, then parses every spec before touching anything: keys must be base64 of 32 bytes, 1 to
  8 interface addresses (not loopback, unspecified or multicast), 1 to 64 allowed IPs, at most 8 DNS servers as IP
  literals, MTU 576 to 9000 (default 1420), keepalive 0 to 65535 and an endpoint `host:port` (an IP literal or a host
  name of letters, digits, dots and dashes). Any failure is `ErrSpec` and the running set stays as it was. The UAPI
  text is rendered only from parsed values, so no field can inject a configuration line (`FuzzParseSpec`).
- An exit whose configuration is unchanged keeps running (open connections survive; a changed `Reconnect` is taken
  as is); a changed one is torn down and started again; one no longer in the set is stopped. Bring-up (endpoint
  resolution, device creation) runs in the background, so `Apply` returns before the tunnel is up. Old devices are
  closed after the pool lock is released.
- The persistent keepalive defaults to 25 s when the config has none: it starts the first handshake right away and
  keeps handshakes fresh on an idle tunnel, which the health below depends on.
- `Health` (and the background tick) reads the device's IPC for every exit, in id order: `up` with a handshake in the last `DownAfter`,
  `connecting` before the first handshake (for at most `DownAfter` after a start), `down` otherwise (error
  `handshake`, or `resolve` / `bind` / `probe`), `off` when the device could not be built from the config (`setup`).
  `RX` and `TX` are bytes since the device started.
- An exit apps use is `down` once packets of theirs got nothing back for `SilentAfter` (25 s, seen at the next tick at the
  latest, so within about 30 s): a live peer answers data within 10 s by the protocol, if only with a keepalive. Any
  byte from the peer makes it `up` again, and while it is silent the pool asks for a handshake at each tick. An idle
  exit sends nothing more for this and is noticed after `DownAfter` as before.
- `Dial` accepts only `tcp`, `tcp4`, `tcp6` to an IP literal inside the exit's allowed IPs (`ErrNetwork`,
  `ErrNoRoute`), returns `ErrUnknown` for an exit not applied and `ErrDown` unless it is `up`. `Dial` decides from
  counters at most 1 s old instead of reading the device's IPC (which renders the whole device state, key included)
  on every connection.
- `Probe` measures a TCP connect through the tunnel to the first DNS server (port 53) that lies inside the allowed IPs
  and has the family of one of the exit's addresses, else to the endpoint under the same condition; with neither it
  is `ErrNoProbe` and the exit's health is untouched. A refused connection counts (the reset came back through the
  tunnel). A probe that gets nothing back within 5 s is `ErrDown` and sets the error `probe`.
- Reconnect: an exit `down` for `Spec.Reconnect` is torn down and started again (endpoint resolved anew); zero means
  never, though WireGuard keeps retrying handshakes on its own and the exit comes back `up` when one succeeds.
  Whatever `Reconnect` says, an exit that failed to resolve its endpoint or bind its UDP socket is started again with
  a backoff of `Tick` doubling up to 5 min, reset once it is `up`.
- Allowed IPs and addresses given as IPv4-mapped IPv6 (`::ffff:10.0.0.0/104`) become the IPv4 prefix (`10.0.0.0/8`);
  a mapped prefix shorter than /96 is `ErrSpec`.
- Closing an exit (`Apply`, a reconnect, `Close`) is safe with traffic in flight in both directions: the stack (`internal/wgnet`)
  ends senders and readers through a `done` channel and never closes the packet channel. The library's own
  `tun/netstack` does close it, which panics ("send on closed channel") when the stack is answering a packet of the peer
  and hangs when nobody reads the tun. Open connections of the exit end with an error. The stack speaks TCP and ICMP only.
- `Close` stops every device and the background loop and waits for them.

Tests run real peer pairs in-process (two netstack devices over loopback UDP) through `exitstest.Run`, plus silence,
reconnect, close under load, allowed-IP, hostile field, shared key and endpoint resolution cases.
