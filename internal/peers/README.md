# peers

Joins Popcan servers with `contracts/join`. Each server has an Ed25519 endpoint key kept in the database. A transport
authenticates both keys and the session code is the same for both transports:

- the relay (`SetRelay`, streams of `popcan/join/1` from `link/iroh`), when it is on;
- TLS 1.3 on `link.joinListen`: both sides present self-signed Ed25519 certificates and the joiner pins the token's main
  key.

The main server listens only while a sync token or a pending join is live. The owner compares four emoji and the
fingerprint and approves on the main server; `Decide` accepts only with that fingerprint. `Decide` returns once the
join is stored and the accept is on its way, or with the reason it was not: `ErrExpired` (the token ran out while the
owner compared), `ErrGone` (the joiner stopped waiting), `ErrRole`. Both rosters live in the `servers` table, and
`OnChange` tells `mesh` when they change.

Roles: a server has at most one main server, and a server with members joins no other. `NewToken` refuses on a server
that has a main server; `Join` refuses a second main server and refuses on a server with members; the main server
checks again before it accepts and the joiner before it stores, under one lock. `PutServer` never changes the role of
a known server, so a join cannot turn a main server into a member or back.

`EndpointKey` returns a copy of the endpoint key for `link/iroh`, so the iroh endpoint ID is the key servers pair with.

`Sign` signs with the endpoint key; the audit export trailer uses it so the owner can check an export against the key nodes pair with.
