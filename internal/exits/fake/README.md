# exits/fake

An in-memory `exits.Pool` for other packages' tests; it passes `exitstest.Run`.

- `Apply` runs `exits.Check` only (no WireGuard field validation) and keeps the set; `Applied()` returns it in id
  order and `Applies()` counts successful calls.
- Every applied exit is `up` unless `SetDown(id, true)` was called (before or after `Apply`); a down exit answers
  `ErrDown` from `Dial` and `Probe`.
- `Dial` accepts only TCP to an IP literal (`ErrNetwork`) and dials with the function given to `SetDialer`, else
  directly; returned connections count bytes into `Health` (`RX` read, `TX` written) and support `CloseWrite`.
- `Probe` answers the latency set with `SetLatency` (1 ms by default) and stores it in `Health`.
- `Close` empties the pool; every later call answers `ErrClosed`.
