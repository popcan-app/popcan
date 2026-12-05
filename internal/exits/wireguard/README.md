# exits/wireguard

The `exits.Pool` implementation: one userspace WireGuard device per exit on `golang.zx2c4.com/wireguard` with its
gVisor netstack tun. No root, no kernel interface, no capabilities; the only host resource an exit uses is one UDP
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
- `Health` reads the device's IPC for every exit, in id order: `up` with a handshake in the last `DownAfter`,
  `connecting` before the first handshake (for at most `DownAfter` after a start), `down` otherwise (error
  `handshake`, or `resolve` / `bind` / `probe`), `off` when the device could not be built from the config (`setup`).
  `RX` and `TX` are bytes since the device started.
- `Dial` accepts only `tcp`, `tcp4`, `tcp6` to an IP literal inside the exit's allowed IPs (`ErrNetwork`,
  `ErrNoRoute`), returns `ErrUnknown` for an exit not applied and `ErrDown` unless it is `up`.
- `Probe` measures a TCP connect through the tunnel to the exit's first DNS server on port 53, or to its endpoint
  when it has none; a refused connection counts (the reset came back through the tunnel). A probe that gets nothing
  back within 5 s is `ErrDown` and sets the error `probe`.
- Reconnect: an exit `down` for `Spec.Reconnect` is torn down and started again (endpoint resolved anew); zero means
  never, though WireGuard keeps retrying handshakes on its own and the exit comes back `up` when one succeeds.
- `Close` stops every device and the background loop and waits for them.

Tests run real peer pairs in-process (two netstack devices over loopback UDP) through `exitstest.Run`, plus silence,
reconnect, allowed-IP, hostile field, shared key and endpoint resolution cases.
