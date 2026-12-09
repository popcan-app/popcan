# link/iroh/irohtest

A fake of `popcan-link` (`contracts/docs/LINK.md` v2) and of the relay behind it, for tests with several whole Popcan servers in one process.

- `Helper()` in a package's `TestMain` turns the test binary into the helper when `link/iroh` starts it, and `TestMain` exits with its code: it reads the key, serves `STATUS`, `ALLOW`, `ACCEPT` and `DIAL` on the socket and connects to the fake relay with plain TCP on loopback.
- `NewRelay()` pairs a `DIAL` with a waiting `ACCEPT` of the dialed endpoint and ALPN and copies bytes both ways; a dial nobody accepts within 2 seconds is refused. Its `URL` is `https` only because sync tokens carry no other scheme; it speaks no TLS, so tests pass their own `Probe`.
- Keys are not proven: a helper says which endpoint it is, and the relay believes it. The real proof is QUIC's and is covered by `make link-it`.
- `Dials` and `Connections` count what reached the relay, for tests that nothing may leave a server.
