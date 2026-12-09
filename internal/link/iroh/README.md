# link/iroh

Connections to other Popcan servers over iroh, through the `popcan-link` helper (`crates/popcan-link`, `contracts/docs/LINK.md` v3). An untrusted-input boundary (SEC-2): everything read from the helper's socket is strict canonical JSON with caps (`FuzzParseAnswers`).

- `Run` supervises the helper. It runs only while `Portal.RelayOn` (the settings `link.enabled` and `link.relay`), the signed bundle lists a relay, and a valid ticket is held. Every 5 seconds it checks the switch and asks `STATUS`. With the switch off nothing is fetched, probed, written or started, a running helper is stopped with its streams, and the stored ticket is deleted; switching back on fetches a new one.
- Relay: the first in bundle order whose `/ping` answers 200 (no redirects, at most 16 tried). The helper is moved when its relay leaves the map, or when the relay has been lost for 2 minutes and another one is the first healthy.
- Ticket: `<dir>/ticket`, asked through `link.Service.RelayTicket`, so it obeys the link's retry window; renewed at `renewAt`, after failures from 1 minute doubling to 1 hour. A stored ticket is used only if it is well formed and names this endpoint. A healthy relay that refuses the endpoint for 2 minutes leads to one fresh ticket an hour. The helper is stopped when the ticket has expired.
- Files: the directory is `0700`; the key and ticket are written with mode `0600` and renamed into place; the key file exists only while the helper starts, and `Run` deletes one left by a server that died during a start. The helper gets no environment variables. On Linux it gets SIGTERM when the server dies.
- A crash restarts it after 1 second, doubling to 5 minutes; a minute of running resets that. A helper whose `STATUS` shows another endpoint ID or protocol version is stopped.
- `Dial(ctx, id, alpn, Route)` returns a `net.Conn` whose `RemoteID` is the dialed key. A relay in the route must be in the signed map, because the helper presents the ticket to it; without one the home relay is used. The accepting side sees a stream only after the dialer's first byte, so the dialer speaks first. At most 35 seconds, less if the context ends.
- `Listen(alpn, peers...)` returns a `net.Listener`, one per ALPN; closing it stops accepting that ALPN. With peers (at most 8), the helper accepts connections on that ALPN only from those endpoint IDs and closes any other right after the handshake, before it holds a connection slot: the mesh listens only for the main server's key, so strangers cannot fill the helper's caps and lock the main server out. Listeners survive helper restarts. At most 4 accepted connections wait for `Accept`.
- `SetKey` replaces the endpoint key after a rotation: on its next step `Run` stops the helper, deletes the ticket (it names the old endpoint) and starts again with the new key; `ID` follows.
- A reset or lost stream reads as end of file: protocols on top carry their own framing.
- Logs carry states and the helper's fixed texts (at most 64 lines a run), never keys, tickets or endpoint IDs.

The binary is `popcan-link` beside the `popcan` binary; there is no setting for the path, so nobody who can change settings can choose what the server executes.

Tests use a fake helper (the test binary itself, `fake_test.go`). `make link-it` runs `TestRealHelpers`: two real helpers and a real `iroh-relay` that admits only their tickets.
