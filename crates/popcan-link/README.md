# popcan-link

The iroh endpoint the Popcan server runs beside itself (DECISIONS 59, 67). The command line, the key and ticket files and the control socket are the contract in `contracts/docs/LINK.md` (v3); `src/proto.rs` is the wire format, `src/link.rs` the endpoint, `src/args.rs` the flags.

Guarantees:

- It connects only to the relay it was given, relays named in a `DIAL`, and the peers it dials; no n0 discovery, DNS lookup service or default relays (`presets::Minimal`).
- Only `popcan/join/1` and `popcan/mesh/1` exist, and none is accepted until the server sends `ALLOW`. An ALPN allowed with endpoint IDs (`ALLOW popcan/mesh/1=<id>`) takes connections only from them; any other is closed right after the handshake.
- Every queue has a cap: 64 handshakes at once within 10 seconds each, 4 held connections per remote, 64 held connections on ALPNs open to anyone (those of listed remotes do not count, so strangers cannot lock out the main server), 8 streams per connection, 64 incoming and 64 dialed streams apart, 32 waiting `ACCEPT`s, 128 control connections, 16 extra relays, 1 KiB per request line.
- `parse_request` is checked by a generated-input test (200 000 lines from the protocol's words with random bytes) that it never panics and that every `ALLOW` it accepts reads back the same.
- A stream header names the key the peer proved in the QUIC handshake, never one it claims.
- A new ticket takes effect without a restart: the endpoint rebinds on the same port once no stream is open, at the latest after 24 hours. iroh keeps the token a relay connection was opened with, so changing the relay map is not enough.
- stderr carries fixed texts only: never the seed, the ticket, an endpoint ID or payloads.

`make rust-check` formats, lints and tests it over loopback and checks `THIRD-PARTY`, the list of linked crates with their licences; a licence outside the allowlist in `scripts/licences.ts` fails the gate. `make crate-licences` rewrites the list after a dependency change. `make link` builds `bin/popcan-link`; `make link-it` runs two of them against a real `iroh-relay` of the same version as the `iroh` pin.
