# deviceapi

The typed client of the device control protocol, version 1 (`device/docs/PROTOCOL.md`), over any `io.ReadWriteCloser` (a sidecar tunnel, a pipe in tests). It is the declared boundary for everything a device sends (SEC-2): no other package decodes device output.

- `New` waits for the `hello` event and refuses any protocol other than `popcan.device` version 1 (`ErrVersion`), a first line that is not `hello`, or no hello within `HelloTimeout` (15 s).
- `Call` sends one request and waits for its reply. Replies are matched by id, so callers may share one client from many goroutines; the device answers in request order. A cancelled context abandons the call; a late reply is dropped.
- Lines are capped at `MaxLine` (8 MiB). A longer line, a line that is not a JSON object, invalid UTF-8, a reply without numeric `id` and `ok`, or an event name outside `[A-Za-z0-9._-]{1,64}` closes the connection: every pending and later call fails with `ErrTooLarge` or `ErrProtocol`. Nothing panics on input; the reader goroutine recovers at its edge (SEC-10).
- Device errors are `*Error` with the device's code (`not_found`, `unsupported`, …). `Error()` carries only the code; the device's message is kept in `Message` (at most 256 bytes) and never logged (SEC-3). Unknown or malformed codes become `internal`.
- Events go to `Events()`, a channel of `EventBuffer` (256) entries. When it is full, events are dropped and counted in `Dropped()`, so a slow consumer never blocks replies (MOD-13). The channel closes with the connection.
- Lists from the device are capped (displays 64, apps 2000, packages 5000, notifications 500, matches 1000) and never `nil`.
- `Upload` speaks the `@popcan.packages` socket protocol: validated header (`[A-Za-z0-9._-]{1,64}` id, 1 byte to 4 GiB, a name without control characters or slashes), exactly `size` bytes streamed, and the device's final reply checked against the size.
- `ToJPEG` and `PNGSize` decode device PNGs with a pixel cap (8192²) for the screen stream.
- `Selector.Validate` enforces the protocol's limits on nested selectors (3 deep, one positional key).

Every decoder has a fuzz target in `fuzz_test.go`. The fake device server for tests and the fake provider is `deviceapitest`.
