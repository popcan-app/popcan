# egress

The server's egress listener (DECISIONS 53): sidecars send connections that should leave through a VPN exit here with
HTTP/1.1 `CONNECT ip:port`, `Proxy-Authorization: Bearer <device egress token>` and `Popcan-Exit: <exit id>`. A SEC-2
package: request heads come from the management network and are untrusted.

## Protocol

- `ParseConnect(head)` takes the head up to and including the empty line. It accepts exactly
  `CONNECT <IP literal>:<port> HTTP/1.1` with CRLF line ends, at most 64 header lines and `MaxHead` (8 KiB) in all,
  header names that are HTTP tokens and values without control characters (no folded lines). The target must be an
  IP literal (IPv4-mapped addresses are unmapped) with a non-zero port, no zone, and not loopback, unspecified,
  multicast or link-local, so the server never resolves a name and never dials its own host. Exactly one valid
  `Popcan-Exit` and at most one `Proxy-Authorization` are allowed; a missing or malformed bearer is `ErrNoToken`.
  `FuzzParseConnect` covers it.
- Answers: `200 Connection established`, then the bytes are spliced; or `400`, `403`, `502`, `503` with
  `Popcan-Reason` and `Connection: close`:

  | Reason         | Code | When                                                                          |
  | -------------- | ---- | ----------------------------------------------------------------------------- |
  | `bad-request`  | 400  | head over 8 KiB, not complete within 10 s, or refused by `ParseConnect`       |
  | `token`        | 403  | no bearer, or `Tokens.Device` does not know it                                |
  | `exit-denied`  | 403  | `Tokens.Allowed(device, exit)` is false (`exits.ReasonDenied`)                |
  | `exit-unknown` | 403  | the device may use the exit, but the pool has no such exit                    |
  | `exit-down`    | 503  | the pool says `ErrDown` (or is closed)                                        |
  | `dial-failed`  | 502  | any other dial error (10 s dial timeout)                                      |
  | `busy`         | 503  | over 1024 connections, 128 heads being read, or 256 connections of the device |

  A device is answered `exit-denied` for every exit it may not use, existing or not, so it cannot probe which exits
  exist. The sidecar always blocks on it: it means the sidecar's config is older than the owner's change, not that the
  exit is gone, so it never counts as a reason to go direct with the kill switch off.

## Guarantees

- Bound only to the address an `AddrSource` gives (`Run` re-checks it every interval, every 2 s while nothing is bound so the listener is up soon after the
  management network first appears, and rebinds when it changes;
  an unspecified address is never bound), on `netplan.PortEgress` unless `Options.Port` says otherwise (`-1` picks an
  ephemeral port, for tests). `Addr()` is the address of that listener, nil while there is none; listeners given to
  `Serve` do not change it.
- Caps: `MaxConns` 1024 connections overall, counted from accept, of which `MaxPending` 128 may still be sending
  their head; `MaxPerDevice` 256 established connections per device; head read deadline `HeadTimeout` 10 s
  (slowloris); idle timeout `IdleTimeout` 5 min with no bytes in either direction; every write has a deadline.
- Splicing keeps half-closes (`CloseWrite`) and forwards bytes the client sent right after its head.
- `exits.Meter.Add(device, exit, n)` receives every spliced byte in both directions, in chunks of at most about 1 MiB
  and at the end of each direction.
- Never logs the token, `Proxy-Authorization` or any header value; refusals are logged at debug level only, with the
  device id, the exit id (validated) and the reason. Each connection, and each direction of its splice, runs with
  `recover` at its edge, so a panic in a `Meter` or `Tokens` implementation closes that connection only.
- `Serve` survives accept errors that are not a closed listener (too many open files, for one) with a backoff from
  5 ms to 1 s; it returns once the listener is closed.
- `Recheck()` asks `Tokens.Allowed` again for every established connection and closes those whose device may no longer
  use their exit, returning how many it closed; `internal/app` calls it after every change the network service
  reports. A connection established while a
  `Recheck` runs is checked once more after it is tracked, so none slips through.
- `Close` closes the listeners and every open connection and waits for them.

`AddrSource` (`EgressAddr(ctx)`) is implemented by `devices/docker` (the server's address on the management network:
its own container's address there when it runs in one, else the network's gateway) and `devices/fake` (127.0.0.1).
With the fake provider `internal/app` binds the listener on that loopback address but advertises `192.0.2.1` (TEST-NET-1)
in the plan, since `netplan` accepts only a global unicast egress address; fake devices never dial it.
