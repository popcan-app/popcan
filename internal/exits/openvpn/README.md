# exits/openvpn

The `exits.Pool` implementation for OpenVPN profiles (`exits.KindOpenVPN`). Each exit runs the `openvpn` binary (2.7 or
later, GPL-2.0) as a separate process; nothing of OpenVPN is linked into Popcan. The tunnel never touches the host's
network stack: OpenVPN is started with `--dev-node unix:<dir>/popcan-openvpn-tun`, so instead of opening a tun device it
spawns that program (a symlink to the running `popcan` binary) and hands it one end of an `AF_UNIX` datagram socket
pair carrying raw IP packets. No root, no `/dev/net/tun`, no capabilities; OpenVPN skips `ifconfig` and routes for this
backend itself. Connections through an exit live in a gVisor netstack fed by that socket, so a refused or failed exit
can never fall back to the host's network.

## Configuration

`New(Options)`: `Log`, `Now`, `Binary` (default `openvpn` on `PATH`, then `/usr/local/sbin`, `/usr/sbin`,
`/usr/local/bin`, `/usr/bin`), `Dir` (where runtime directories are made, default the system temp directory; must not
contain spaces, quotes or backslashes), `Self` (the program the symlink points at, default `os.Executable`),
`DownAfter` (default 120 s), `Tick` (default 5 s). The image ships a static OpenVPN 2.7 as `/usr/local/sbin/openvpn`.

## Behaviour

- `Apply` runs `exits.Check` and refuses (`ErrSpec`, the running set unchanged) every spec whose profile does not
  survive a render and `routing.ParseOpenVPN` round trip unchanged, so a stored value can never add a line to the
  config. `Validate` does the same without applying (used by `exits/mux`).
- Per exit a fresh `0700` directory holds the rendered profile (`0600`), the login file (`0600`, only for
  `auth-user-pass`), the symlink and the unix socket the helper reports to. It is removed when the process ends. The
  config is rendered only from parsed values: `client`, `script-security 2` (needed for `unix:`), `dns-updown disable`
  (no DNS script), `disable-dco`, `auth-retry none`, `auth-nocache`, the remotes, TLS and cipher options, compression as
  given, `ping 10`/`ping-restart 60` unless the profile sets its own, and the inline keys. OpenVPN gets an environment
  with `PATH` only.
- The helper (`Child`, run by `cmd/popcan` when started as `popcan-openvpn-tun`) sends one hello over the socket:
  `{"v":1,"env":{…}}` and a newline, with the packet socket as `SCM_RIGHTS`. The env carries only `TUNTAP_*`,
  `ifconfig_*`, `foreign_option_*` and `dns_server_*` (values up to 256 bytes, at most 128). The server parses it in
  `parseHello` (SEC-2: what the VPN server pushed): `tun` only, MTU 576 to 9000, an IPv4 address with a contiguous
  netmask and/or an IPv6 address with 1 to 128 bits, never loopback, unspecified, multicast or mapped; up to 8 DNS
  servers from `dhcp-option DNS`/`DNS6` and `--dns` server addresses, in option order. Exactly one descriptor, and it
  must be a datagram socket; anything else is closed and refused (`FuzzParseHello`). The helper then waits until the
  server closes the socket or OpenVPN sends `SIGINT`.
- A new hello (OpenVPN reopens its tun after a `ping-restart` or `SIGUSR1`) replaces the link; open connections of the
  old one end. When the helper's control socket closes, the link is dropped at once.
- `Health`: `up` while a link exists (`LastHandshake` is when it arrived); `connecting` after a start until a link
  arrives, for at most `DownAfter`; `down` otherwise with error `connect`, `auth` (OpenVPN printed `AUTH_FAILED`),
  `options` (OpenVPN refused the profile), `exited` or `start`; `off` with `login` (the profile needs a login and none
  is valid) or `openvpn-missing` (no binary), which are not retried until the spec changes. `RX` and `TX` are IP bytes
  through the link since the exit was applied. OpenVPN's output is read only for those two markers, line by line with
  a 4 KiB cap, and never logged.
- An exit whose apps get no answer for 15 s is probed as `Probe` does, and is `down` (`connect`) when a target that
  answered on this link before gives none within 5 s, so within about 30 s. It is probed at each tick until something
  comes back. A server whose name server takes no TCP cannot be told apart from a slow one: there OpenVPN's
  `ping-restart` decides, a minute or what the server says. An idle exit gets one probe when its link arrives and no more.
- `Dial` accepts only `tcp`, `tcp4`, `tcp6` to an IP literal of a family the link has, never loopback, unspecified or
  multicast (`ErrNetwork`, `ErrNoRoute`), and returns `ErrDown` unless the exit is `up`.
- `Probe` measures a TCP connect through the tunnel to port 53 of the first pushed DNS server, then the profile's
  `dhcp-option DNS`, of a family the link has; a refused connection counts. With none it is `ErrNoProbe`.
- Reconnect: OpenVPN reconnects on its own while it runs. A process that ended is started again after `Tick`, doubling
  up to 5 min, reset once a link arrives. An exit `down` for `Spec.Reconnect` (when not zero) is stopped and started
  again. Stopping sends `SIGTERM` and `SIGKILL` after 5 s.
- `Close` stops every process and waits for them.

Tests run the conformance suite against the test binary acting as OpenVPN (it reads the rendered profile, spawns the
real helper through the symlink with a socket pair and serves an echo port from its own netstack), plus login,
authentication failure with backoff, process exit, link replacement, a dropped link that refuses, dial targets,
runtime file modes and removal, hostile specs and the hello parser. `it_test.go` (`make it`, with
`POPCAN_IT_OVPN_*`) runs the real binary, unprivileged, against a real OpenVPN server.
