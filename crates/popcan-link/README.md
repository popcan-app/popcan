# popcan-link

The iroh endpoint the Popcan server runs beside itself (DECISIONS 59, 67). The command line, the key and ticket files and the control socket are the contract in `contracts/docs/LINK.md` (v2); `src/proto.rs` is the wire format, `src/link.rs` the endpoint, `src/args.rs` the flags.

Guarantees:

- It connects only to the relay it was given, relays named in a `DIAL`, and the peers it dials; no n0 discovery, DNS lookup service or default relays (`presets::Minimal`).
- Only `popcan/join/1` and `popcan/mesh/1` exist, and none is accepted until the server sends `ALLOW`.
- Every queue has a cap: 64 streams, 32 waiting `ACCEPT`s, 128 control connections, 64 incoming connections with 8 streams each, 16 extra relays, 1 KiB per request line.
- A stream header names the key the peer proved in the QUIC handshake, never one it claims.
- A new ticket takes effect without a restart: the endpoint rebinds on the same port once no stream is open, at the latest after 24 hours. iroh keeps the token a relay connection was opened with, so changing the relay map is not enough.
- stderr carries fixed texts only: never the seed, the ticket, an endpoint ID or payloads.

`make rust-check` formats, lints and tests it over loopback and checks `THIRD-PARTY`, the list of linked crates with their licences; a licence outside the allowlist in `scripts/licences.ts` fails the gate. `make crate-licences` rewrites the list after a dependency change. `make link` builds `bin/popcan-link`; `make link-it` runs two of them against a real `iroh-relay` of the same version as the `iroh` pin.
